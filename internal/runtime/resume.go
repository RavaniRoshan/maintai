package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/policy"
)

// TaskCheckpoint stores engine-independent durable task continuity state (§26, R19, T19).
type TaskCheckpoint struct {
	PRRunID                string           `json:"prRunId,omitempty"`
	ReviewSignal           string           `json:"reviewSignal,omitempty"`
	ReviewReason           string           `json:"reviewReason,omitempty"`
	ReviewSummary          string           `json:"reviewSummary,omitempty"`
	StartedReview          string           `json:"startedReview,omitempty"`
	ReviewRevisions        int              `json:"reviewRevisions,omitempty"`
	CompletedReviewSignals []string         `json:"completedReviewSignals,omitempty"`
	PRHead                 string           `json:"prHead,omitempty"`
	PRBranch               string           `json:"prBranch,omitempty"`
	PRBaseBranch           string           `json:"prBaseBranch,omitempty"`
	PRRepo                 string           `json:"prRepo,omitempty"`
	PendingModel           string           `json:"pendingModel,omitempty"`
	PendingRoutingDigest   string           `json:"pendingRoutingDigest,omitempty"`
	PendingAttempt         int              `json:"pendingAttempt,omitempty"`
	PendingRouteExpires    time.Time        `json:"pendingRouteExpires,omitzero"`
	Step                   string           `json:"step"`
	BaseRev                string           `json:"baseRev,omitempty"`
	Findings               string           `json:"findings,omitempty"`
	PatchProvider          string           `json:"patchProvider,omitempty"`
	PatchArtifactRef       string           `json:"patchArtifactRef,omitempty"`
	EvidenceID             string           `json:"evidenceId,omitempty"`
	Grade                  core.Grade       `json:"grade,omitempty"`
	Disposition            core.Disposition `json:"disposition,omitempty"`
	BundleDir              string           `json:"bundleDir,omitempty"`
	EngineHistory          []string         `json:"engineHistory,omitempty"`
	NextAction             string           `json:"nextAction,omitempty"`
	Reason                 string           `json:"reason,omitempty"`
}

// ResumeInput specifies parameters to resume a paused/investigated task (optionally on a new engine).
type ResumeInput struct {
	RoutingPolicy  string
	Model          string
	NoEscalation   bool
	ApproveModel   bool
	RepoRoot       string
	TaskID         string
	OverrideEngine string
	Actor          string
	OutputDir      string
}

// ResumeTask revalidates grant authority and policy, then continues from the durable checkpoint
// without requiring any prior engine's private session (R19, T19, B16).
func (s *Service) ResumeTask(ctx context.Context, in ResumeInput) (SolveResult, error) {
	if in.TaskID == "" {
		return SolveResult{}, core.InvalidInput("missing_task_id", "task ID is required")
	}
	if ds, err := s.store.GetDaemonState(ctx); err == nil && ds.PausedAll {
		return SolveResult{}, core.Blocked("service_paused", "global admission is paused; run resume --all first")
	}

	task, err := s.store.GetTask(ctx, in.TaskID)
	if err != nil {
		return SolveResult{}, err
	}
	if task.State == core.TaskTerminal {
		return SolveResult{}, core.Blocked("task_already_terminal", fmt.Sprintf("task %s is already terminal", task.TaskID))
	}

	inst, hasInst, err := s.loadInstallation()
	if err != nil {
		return SolveResult{}, err
	}
	if !hasInst {
		return SolveResult{}, core.MissingCapability("installation_config_missing", fmt.Sprintf("missing %s/installation.yaml", s.homeDir))
	}

	repoRoot := in.RepoRoot
	if repoRoot == "" {
		if repoRec, err := s.store.GetRepository(ctx, task.RepoID); err == nil {
			repoRoot = repoRec.RootPath
		}
	}
	rep, err := s.discoverReport(ctx, repoRoot, inst)
	if err != nil {
		return SolveResult{}, err
	}

	manifest := rep.CandidateManifest
	if in.OverrideEngine != "" {
		if inst.Routing != nil {
			return SolveResult{}, core.AuthDenied("routing_engine_override_denied", "configured routing owns the inference binding")
		}
		for i := range manifest.Spec.Agents {
			if manifest.Spec.Agents[i].Name == task.AgentName {
				manifest.Spec.Agents[i].Engine = in.OverrideEngine
			}
		}
	}
	eff, err := policy.ResolveEffectivePolicy(manifest, task.AgentName, inst)
	if err != nil {
		return SolveResult{}, err
	}
	rep.CandidateManifest = manifest

	actor := in.Actor
	if actor == "" {
		actor = s.currentActor()
	}
	if len(eff.TrustedActors) > 0 && !containsStr(eff.TrustedActors, actor) {
		return SolveResult{}, core.AuthDenied("untrusted_actor", fmt.Sprintf("actor %q is not in trustedActors", actor))
	}

	var chk TaskCheckpoint
	if err := json.Unmarshal([]byte(task.CheckpointJSON), &chk); err != nil {
		return SolveResult{}, err
	}
	if chk.PRHead != "" && task.RemoteMarker != "" {
		review, err := s.RefreshReview(ctx, task.TaskID)
		if err != nil {
			return SolveResult{}, err
		}
		if review.PendingSignal == "" || review.Task.State != core.TaskInReview {
			return SolveResult{Task: review.Task}, core.Blocked("review_revision_unavailable", "no authorized revision is pending for the tracked pull request")
		}
		task = review.Task
		if err := json.Unmarshal([]byte(task.CheckpointJSON), &chk); err != nil {
			return SolveResult{}, err
		}
		if chk.StartedReview != chk.ReviewSignal {
			chk.StartedReview = chk.ReviewSignal
			chk.ReviewRevisions++
			data, _ := json.Marshal(chk)
			if err := s.store.ApplyReviewCheckpoint(ctx, task.TaskID, task.Version, task.State, string(data), ""); err != nil {
				return SolveResult{}, err
			}
			task, err = s.store.GetTask(ctx, task.TaskID)
			if err != nil {
				return SolveResult{}, err
			}
		}
	}
	chk.EngineHistory = append(chk.EngineHistory, eff.Agent.Engine)

	objective := task.ObjectiveSnapshot
	if chk.ReviewReason != "" {
		objective += "\n\nCurrent review signal (" + chk.ReviewReason + "): " + chk.ReviewSummary
	}
	if chk.Findings != "" {
		objective += "\n\nPrior checkpoint findings:\n" + chk.Findings
	}

	return s.executeMaintenance(ctx, pipelineInput{
		RepoReport:   rep,
		Task:         task,
		Effective:    eff,
		Installation: inst,
		Mode:         core.ModeImplement,
		StepName:     "resume",
		ActionLabel:  "resume",
		Actor:        actor,
		Objective:    objective,
		Checkpoint:   chk,
		OutputDir:    in.OutputDir,
	}, routingOverride{Model: in.Model, NoEscalation: in.NoEscalation, Approve: in.ApproveModel, Manual: true, PolicyDigest: in.RoutingPolicy})
}

func truncateStr(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}
