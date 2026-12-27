package runtime

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/policy"
)

// TaskCheckpoint stores engine-independent durable task continuity state (§26, R19, T19).
type TaskCheckpoint struct {
	Step             string           `json:"step"`
	BaseRev          string           `json:"baseRev,omitempty"`
	Findings         string           `json:"findings,omitempty"`
	PatchArtifactRef string           `json:"patchArtifactRef,omitempty"`
	EvidenceID       string           `json:"evidenceId,omitempty"`
	Grade            core.Grade       `json:"grade,omitempty"`
	Disposition      core.Disposition `json:"disposition,omitempty"`
	BundleDir        string           `json:"bundleDir,omitempty"`
	EngineHistory    []string         `json:"engineHistory,omitempty"`
	NextAction       string           `json:"nextAction,omitempty"`
	Reason           string           `json:"reason,omitempty"`
}

// ResumeInput specifies parameters to resume a paused/investigated task (optionally on a new engine).
type ResumeInput struct {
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
	_ = json.Unmarshal([]byte(task.CheckpointJSON), &chk)
	chk.EngineHistory = append(chk.EngineHistory, eff.Agent.Engine)

	objective := task.ObjectiveSnapshot
	if chk.Findings != "" {
		objective += "\n\nPrior checkpoint findings:\n" + chk.Findings
	}

	return s.executeTaskPipeline(ctx, pipelineInput{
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
	})
}

func truncateStr(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}
