package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/delivery"
	"github.com/RavaniRoshan/maintai/internal/engines"
	"github.com/RavaniRoshan/maintai/internal/evidence"
	"github.com/RavaniRoshan/maintai/internal/inventory"
	"github.com/RavaniRoshan/maintai/internal/knowledge"
	"github.com/RavaniRoshan/maintai/internal/policy"
	"github.com/RavaniRoshan/maintai/internal/sources"
	"github.com/RavaniRoshan/maintai/internal/state"
	"github.com/RavaniRoshan/maintai/internal/workspace"
	"github.com/google/uuid"
)

// Service orchestrates discovery, planning, registration, execution, verification, and delivery (§11-12).
type Service struct {
	homeDir   string
	store     *state.Store
	validator *policy.Validator
	knowledge *knowledge.Service
	clock     core.Clock

	mu            sync.Mutex
	activeCancels map[string]context.CancelFunc
}

// SolveInput defines parameters for `maintainer solve`.
type SolveInput struct {
	RepoRoot   string
	AgentName  string
	Actor      string
	FilePath   string
	LocalText  string
	BareTarget string
	OutputDir  string
}

// SolveResult returns the persisted task, verification evidence, and exported local bundle.
type SolveResult struct {
	Task     state.TaskRecord          `json:"task"`
	RunID    string                    `json:"runId"`
	Evidence core.VerificationEvidence `json:"evidence"`
	Bundle   delivery.LocalBundle      `json:"bundle"`
	Reused   bool                      `json:"reused"`
}

// ApplyResult summarizes an idempotent plan application.
type ApplyResult struct {
	RepoID     string   `json:"repoId"`
	PlanID     string   `json:"planId"`
	Generation int      `json:"generation"`
	Agents     []string `json:"agents"`
}

// ValidateResult reports manifest and policy validation findings.
type ValidateResult struct {
	ManifestPath        string `json:"manifestPath"`
	Valid               bool   `json:"valid"`
	InstallationChecked bool   `json:"installationChecked"`
	AgentCount          int    `json:"agentCount"`
}

// StatusResult summarizes repository registration, tasks, and latest evidence.
type StatusResult struct {
	HomeDir    string                  `json:"homeDir"`
	Repository *state.RepositoryRecord `json:"repository,omitempty"`
	Tasks      []state.TaskRecord      `json:"tasks"`
	Evidence   []state.EvidenceRecord  `json:"evidence,omitempty"`
}

// LogsResult returns redacted task audit history and checkpoint details.
type LogsResult struct {
	Task  state.TaskRecord    `json:"task"`
	Audit []state.AuditRecord `json:"audit"`
}

var digitsOnlyRe = regexp.MustCompile(`^[0-9]+$`)

// DefaultHomeDir resolves the operator-owned state directory outside repository checkouts.
func DefaultHomeDir() (string, error) {
	if env := strings.TrimSpace(os.Getenv("MAINTAINER_HOME")); env != "" {
		return filepath.Abs(env)
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_STATE_HOME")); xdg != "" {
		return filepath.Join(xdg, "maintainer"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "maintainer"), nil
}

// NewService initializes durable state and contract validators under homeDir.
func NewService(ctx context.Context, homeDir string, clk core.Clock) (*Service, error) {
	if homeDir == "" {
		var err error
		homeDir, err = DefaultHomeDir()
		if err != nil {
			return nil, core.MissingCapability("home_dir_unavailable", err.Error())
		}
	}
	if clk == nil {
		clk = core.RealClock{}
	}
	if err := os.MkdirAll(homeDir, 0o700); err != nil {
		return nil, fmt.Errorf("create maintainer home: %w", err)
	}
	st, err := state.OpenStore(ctx, filepath.Join(homeDir, "state.db"), filepath.Join(homeDir, "artifacts"), clk)
	if err != nil {
		return nil, err
	}
	v, err := policy.NewEmbeddedValidator()
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	return &Service{
		homeDir:       homeDir,
		store:         st,
		validator:     v,
		knowledge:     knowledge.NewService(st, clk),
		clock:         clk,
		activeCancels: make(map[string]context.CancelFunc),
	}, nil
}

// Close closes the underlying durable state store.
func (s *Service) Close() error {
	if s == nil || s.store == nil {
		return nil
	}
	return s.store.Close()
}

func (s *Service) loadInstallation() (policy.InstallationConfig, bool, error) {
	candidates := []string{filepath.Join(s.homeDir, "installation.yaml")}
	if cfgHome := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); cfgHome != "" {
		candidates = append(candidates, filepath.Join(cfgHome, "maintainer", "installation.yaml"))
	} else if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates, filepath.Join(home, ".config", "maintainer", "installation.yaml"))
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			cfg, loadErr := policy.LoadInstallation(p)
			return cfg, true, loadErr
		}
	}
	return policy.InstallationConfig{}, false, nil
}

func (s *Service) proposalPath(repoID string) string {
	return filepath.Join(s.homeDir, "repos", repoID, "proposal.yaml")
}

func (s *Service) currentActor() string {
	if u := strings.TrimSpace(os.Getenv("USER")); u != "" {
		return "local:" + u
	}
	return "local:operator"
}

func (s *Service) discoverReport(ctx context.Context, repoRoot string, inst policy.InstallationConfig) (inventory.DiscoveryReport, error) {
	report, err := inventory.DiscoverRepository(ctx, inventory.DiscoverInput{
		RepoRoot:     repoRoot,
		Validator:    s.validator,
		Installation: inst,
	})
	if err != nil {
		return inventory.DiscoveryReport{}, err
	}
	if existing, err := s.store.GetRepository(ctx, report.RepoID); err == nil && existing.AppliedGeneration > 0 {
		report, err = inventory.DiscoverRepository(ctx, inventory.DiscoverInput{
			RepoRoot:         repoRoot,
			RepoID:           report.RepoID,
			ActiveGeneration: existing.AppliedGeneration,
			Validator:        s.validator,
			Installation:     inst,
		})
		if err != nil {
			return inventory.DiscoveryReport{}, err
		}
	}
	return report, nil
}

func (s *Service) persistDiscovery(ctx context.Context, report inventory.DiscoveryReport) error {
	if err := s.store.UpsertRepository(ctx, state.RepositoryRecord{
		RepoID:       report.RepoID,
		RootPath:     report.RepoRoot,
		PolicyDigest: report.Plan.ConfigDigest,
	}); err != nil {
		return err
	}
	planBytes, _ := json.Marshal(report.Plan)
	return s.store.SavePlan(ctx, state.PlanRecord{
		PlanID:       report.Plan.PlanID,
		RepoID:       report.RepoID,
		BaseRev:      report.BaseRev,
		ConfigDigest: report.Plan.ConfigDigest,
		Generation:   report.Plan.NextGeneration,
		PlanJSON:     string(planBytes),
	})
}

// Init performs read-only discovery, saves local proposals outside the checkout, and exports only when requested (R01-R02).
func (s *Service) Init(ctx context.Context, repoRoot, exportPath string, force bool) (inventory.DiscoveryReport, error) {
	inst, _, err := s.loadInstallation()
	if err != nil {
		return inventory.DiscoveryReport{}, err
	}
	report, err := s.discoverReport(ctx, repoRoot, inst)
	if err != nil {
		return inventory.DiscoveryReport{}, err
	}
	if err := s.persistDiscovery(ctx, report); err != nil {
		return inventory.DiscoveryReport{}, err
	}

	propPath := s.proposalPath(report.RepoID)
	if err := os.MkdirAll(filepath.Dir(propPath), 0o700); err != nil {
		return inventory.DiscoveryReport{}, err
	}
	if err := os.WriteFile(propPath, []byte(report.ManifestYAML), 0o600); err != nil {
		return inventory.DiscoveryReport{}, err
	}

	if exportPath != "" {
		if err := inventory.ExportManifest(exportPath, report.ManifestYAML, force); err != nil {
			return inventory.DiscoveryReport{}, err
		}
	}

	_ = s.store.AppendAudit(ctx, state.AuditRecord{
		AuditID:  "aud_" + uuid.NewString()[:10],
		Actor:    s.currentActor(),
		Action:   "init",
		Target:   report.RepoID,
		AfterRef: report.Plan.PlanID,
		Result:   "ok",
		Message:  fmt.Sprintf("discovered stack=%s ready=%t", report.Stack, report.Plan.Ready),
	})
	return report, nil
}

// Validate checks manifest syntax, Draft 2020-12 schema, §16 semantics, and installation bindings without network calls.
func (s *Service) Validate(ctx context.Context, repoRoot, filePath string) (ValidateResult, error) {
	target := filePath
	var raw []byte
	var err error
	if target != "" {
		raw, err = os.ReadFile(target)
		if err != nil {
			return ValidateResult{}, core.InvalidInput("manifest_unreadable", fmt.Sprintf("cannot read %s: %v", target, err))
		}
	} else {
		committedPath := filepath.Join(repoRoot, ".maintainer", "maintainer.yaml")
		if b, readErr := os.ReadFile(committedPath); readErr == nil {
			target = committedPath
			raw = b
		} else {
			inst, _, instErr := s.loadInstallation()
			if instErr != nil {
				return ValidateResult{}, instErr
			}
			rep, discErr := inventory.DiscoverRepository(ctx, inventory.DiscoverInput{
				RepoRoot:     repoRoot,
				Validator:    s.validator,
				Installation: inst,
			})
			if discErr != nil {
				return ValidateResult{}, discErr
			}
			propPath := s.proposalPath(rep.RepoID)
			if b, propErr := os.ReadFile(propPath); propErr == nil {
				target = propPath
				raw = b
			} else {
				target = "(discovered-proposal)"
				raw = []byte(rep.ManifestYAML)
			}
		}
	}

	m, err := s.validator.ParseManifest(raw)
	if err != nil {
		return ValidateResult{}, err
	}

	inst, hasInst, err := s.loadInstallation()
	if err != nil {
		return ValidateResult{}, err
	}
	if hasInst {
		for _, ag := range m.Spec.Agents {
			if _, err := policy.ResolveEffectivePolicy(m, ag.Name, inst); err != nil {
				return ValidateResult{}, err
			}
		}
	}

	return ValidateResult{
		ManifestPath:        target,
		Valid:               true,
		InstallationChecked: hasInst,
		AgentCount:          len(m.Spec.Agents),
	}, nil
}

// Plan generates and persists a deterministic plan preview without modifying registrations or calling models.
func (s *Service) Plan(ctx context.Context, repoRoot string) (inventory.PlanProposal, error) {
	rep, err := s.Init(ctx, repoRoot, "", false)
	if err != nil {
		return inventory.PlanProposal{}, err
	}
	return rep.Plan, nil
}

// Apply verifies freshness and capability readiness, then transactionally registers the plan (R03, T03).
func (s *Service) Apply(ctx context.Context, repoRoot, planID string) (ApplyResult, error) {
	inst, hasInst, err := s.loadInstallation()
	if err != nil {
		return ApplyResult{}, err
	}
	if !hasInst {
		return ApplyResult{}, core.MissingCapability("installation_config_missing", fmt.Sprintf("missing %s/installation.yaml", s.homeDir))
	}

	rep, err := s.discoverReport(ctx, repoRoot, inst)
	if err != nil {
		return ApplyResult{}, err
	}

	if planID == "" {
		planID = rep.Plan.PlanID
	} else if planID != rep.Plan.PlanID {
		stored, getErr := s.store.GetPlan(ctx, planID)
		if getErr != nil {
			return ApplyResult{}, getErr
		}
		if stored.ConfigDigest != rep.Plan.ConfigDigest || stored.BaseRev != rep.BaseRev {
			return ApplyResult{}, core.Blocked("stale_plan", fmt.Sprintf("plan %s does not match current repository state (expected %s)", planID, rep.Plan.PlanID))
		}
	}

	if !rep.Plan.Ready {
		return ApplyResult{}, core.MissingCapability("plan_blocked", strings.Join(rep.Plan.Blockers, "; "))
	}
	if err := s.persistDiscovery(ctx, rep); err != nil {
		return ApplyResult{}, err
	}

	var agentRecs []state.AgentRecord
	var agentNames []string
	for _, ag := range rep.CandidateManifest.Spec.Agents {
		eff, err := policy.ResolveEffectivePolicy(rep.CandidateManifest, ag.Name, inst)
		if err != nil {
			return ApplyResult{}, err
		}
		cfgBytes, _ := json.Marshal(eff)
		agentRecs = append(agentRecs, state.AgentRecord{
			RepoID:     rep.RepoID,
			Name:       ag.Name,
			ConfigJSON: string(cfgBytes),
		})
		agentNames = append(agentNames, ag.Name)
	}

	gen, err := s.store.ApplyPlan(ctx, planID, rep.Plan.ActiveGeneration, agentRecs)
	if err != nil {
		return ApplyResult{}, err
	}

	_ = s.store.AppendAudit(ctx, state.AuditRecord{
		AuditID:  "aud_" + uuid.NewString()[:10],
		Actor:    s.currentActor(),
		Action:   "apply",
		Target:   rep.RepoID,
		AfterRef: planID,
		Result:   "ok",
		Message:  fmt.Sprintf("applied generation=%d agents=%v", gen, agentNames),
	})

	return ApplyResult{
		RepoID:     rep.RepoID,
		PlanID:     planID,
		Generation: gen,
		Agents:     agentNames,
	}, nil
}

// Solve executes one bounded maintenance workflow end-to-end: intake -> lease -> sandbox -> adapter -> diff -> verify -> bundle (§7, R04).
func (s *Service) Solve(ctx context.Context, in SolveInput) (SolveResult, error) {
	if ds, err := s.store.GetDaemonState(ctx); err == nil && ds.PausedAll {
		msg := "global admission is paused"
		if ds.PauseReason != "" {
			msg += ": " + ds.PauseReason
		}
		return SolveResult{}, core.Blocked("service_paused", msg)
	}

	inst, hasInst, err := s.loadInstallation()
	if err != nil {
		return SolveResult{}, err
	}
	if !hasInst {
		return SolveResult{}, core.MissingCapability("installation_config_missing", fmt.Sprintf("missing %s/installation.yaml", s.homeDir))
	}

	rep, err := s.Init(ctx, in.RepoRoot, "", false)
	if err != nil {
		return SolveResult{}, err
	}

	eff, err := policy.ResolveEffectivePolicy(rep.CandidateManifest, in.AgentName, inst)
	if err != nil {
		return SolveResult{}, err
	}

	actor := in.Actor
	if actor == "" {
		actor = s.currentActor()
	}
	if len(eff.TrustedActors) > 0 && !containsStr(eff.TrustedActors, actor) {
		return SolveResult{}, core.AuthDenied("untrusted_actor", fmt.Sprintf("actor %q is not in trustedActors", actor))
	}

	localText := in.LocalText
	if in.FilePath == "" && localText == "" && in.BareTarget != "" {
		if digitsOnlyRe.MatchString(in.BareTarget) {
			if rep.CandidateManifest.Spec.Source == "local" {
				return SolveResult{}, core.InvalidInput("numeric_requires_local_flag", "bare numeric argument requires --local when source=local, or pass --file PATH")
			}
			return SolveResult{}, core.MissingCapability("github_unconfigured", "GitHub issue retrieval is not configured; use --file PATH or --local TEXT")
		}
		localText = in.BareTarget
	}

	task, created, err := sources.IngestLocalTask(ctx, s.store, s.clock, sources.LocalTaskInput{
		RepoID:    rep.RepoID,
		BaseRev:   rep.BaseRev,
		Actor:     actor,
		Policy:    eff,
		FilePath:  in.FilePath,
		LocalText: localText,
	})
	if err != nil {
		return SolveResult{}, err
	}

	if !created {
		if prevEv, err := s.store.LatestEvidence(ctx, task.TaskID); err == nil && prevEv.Valid && prevEv.Disposition != core.DispositionBlocked {
			var parsedEv core.VerificationEvidence
			_ = json.Unmarshal([]byte(prevEv.EvidenceJSON), &parsedEv)
			return SolveResult{Task: task, RunID: prevEv.RunID, Evidence: parsedEv, Reused: true}, nil
		}
	}

	var chk TaskCheckpoint
	_ = json.Unmarshal([]byte(task.CheckpointJSON), &chk)
	chk.EngineHistory = append(chk.EngineHistory, eff.Agent.Engine)

	res, err := s.executeTaskPipeline(ctx, pipelineInput{
		RepoReport:   rep,
		Task:         task,
		Effective:    eff,
		Installation: inst,
		Mode:         core.ModeImplement,
		StepName:     "implement",
		ActionLabel:  "solve",
		Actor:        actor,
		Objective:    task.ObjectiveSnapshot,
		Checkpoint:   chk,
		OutputDir:    in.OutputDir,
	})
	if err != nil {
		return SolveResult{}, err
	}
	res.Reused = !created
	return res, nil
}

type pipelineInput struct {
	RepoReport   inventory.DiscoveryReport
	Task         state.TaskRecord
	Effective    policy.EffectivePolicy
	Installation policy.InstallationConfig
	Mode         core.AdapterMode
	StepName     string
	ActionLabel  string
	Actor        string
	Objective    string
	Checkpoint   TaskCheckpoint
	OutputDir    string
}

func (s *Service) executeTaskPipeline(ctx context.Context, in pipelineInput) (SolveResult, error) {
	task := in.Task
	rep := in.RepoReport
	eff := in.Effective
	inst := in.Installation
	chk := in.Checkpoint

	grant, err := s.store.GetGrant(ctx, task.GrantID)
	if err != nil {
		return SolveResult{}, err
	}
	if grant.Validity != core.GrantActive || !grant.ExpiresAt.After(s.clock.Now().UTC()) {
		return SolveResult{}, core.AuthDenied("grant_inactive", fmt.Sprintf("grant %s is %s", grant.GrantID, grant.Validity))
	}

	runID := "r_" + uuid.NewString()[:8]
	leaseTTL := time.Duration(eff.Limits.TaskSeconds) * time.Second
	lease, err := s.store.AcquireLease(ctx, task.TaskID, runID, in.StepName, eff.Engine.AdapterType, "", leaseTTL)
	if err != nil {
		return SolveResult{}, err
	}

	if err := s.store.AcquirePathLocks(ctx, task.RepoID, task.TaskID, runID, lease.FencingToken, eff.WritePaths, leaseTTL); err != nil {
		_ = s.store.FinishExecution(ctx, runID, lease.FencingToken, core.OutcomeError, err.Error(), core.TaskBlocked, `{"step":"waiting","reason":"path_lock_conflict"}`)
		return SolveResult{}, err
	}
	defer func() {
		_ = s.store.ReleasePathLocks(context.Background(), task.TaskID)
	}()

	if err := s.store.ReserveBudget(ctx, "res_"+runID, task.TaskID, runID, eff.Limits.TaskSeconds, eff.Limits.TaskSeconds, inst.MaxCostMicrosUSD); err != nil {
		_ = s.store.FinishExecution(ctx, runID, lease.FencingToken, core.OutcomeError, err.Error(), core.TaskBlocked, `{"step":"blocked","reason":"budget_exhausted"}`)
		return SolveResult{}, err
	}

	runCtx, cancelRun := context.WithCancel(ctx)
	s.registerRunCancel(runID, cancelRun)
	defer func() {
		s.unregisterRunCancel(runID)
		cancelRun()
	}()
	_, _ = s.store.AppendTaskEvent(ctx, task.TaskID, rep.RepoID, runID, "execution.started", fmt.Sprintf(`{"engine":%q}`, eff.Engine.AdapterType))

	wsRoot := filepath.Join(s.homeDir, "workspaces")
	ws, err := workspace.PrepareSandboxWorkspace(runCtx, wsRoot, rep.RepoRoot, task.BaseRev, runID)
	if err != nil {
		_ = s.store.FinishExecution(ctx, runID, lease.FencingToken, core.OutcomeError, err.Error(), core.TaskBlocked, `{"step":"blocked","reason":"workspace_prepare_failed"}`)
		return SolveResult{}, err
	}
	defer func() { _ = ws.Cleanup() }()

	adapter, err := s.selectAdapter(eff.Engine)
	if err != nil {
		_ = s.store.FinishExecution(ctx, runID, lease.FencingToken, core.OutcomeError, err.Error(), core.TaskBlocked, `{"step":"blocked","reason":"adapter_select_failed"}`)
		return SolveResult{}, err
	}
	if _, err := adapter.Probe(runCtx, eff.Engine); err != nil {
		_ = s.store.FinishExecution(ctx, runID, lease.FencingToken, core.OutcomeError, err.Error(), core.TaskBlocked, `{"step":"blocked","reason":"adapter_probe_failed"}`)
		return SolveResult{}, err
	}
	if err := CheckModelEndpoint(runCtx, eff.Engine); err != nil {
		_ = s.store.FinishExecution(ctx, runID, lease.FencingToken, core.OutcomeError, err.Error(), core.TaskPaused, `{"step":"paused","reason":"model_endpoint_unavailable"}`)
		return SolveResult{}, err
	}

	req := core.AdapterRequest{
		Version:     1,
		TaskID:      task.TaskID,
		RunID:       runID,
		Base:        task.BaseRev,
		Mode:        in.Mode,
		WritePaths:  eff.WritePaths,
		Objective:   truncateStr(in.Objective, 4096),
		ContextRefs: []string{sanitizeContextRef(task.CanonicalKey)},
		Limits: core.AdapterLimits{
			RemainingSeconds:  eff.Limits.TaskSeconds,
			RemainingAttempts: eff.Limits.MaxAttempts,
			MaxOutputBytes:    1024 * 1024,
		},
	}

	started := s.clock.Now()
	adapterRes, execErr := adapter.Execute(runCtx, eff.Engine, ws, req)
	elapsedSec := max(1, int(s.clock.Now().Sub(started).Seconds()))

	var inTok, outTok int
	var cost *int64
	if adapterRes.Usage != nil {
		inTok = adapterRes.Usage.InputTokens
		outTok = adapterRes.Usage.OutputTokens
		cost = adapterRes.Usage.CostMicrosUSD
	}
	_ = s.store.SettleReservation(ctx, task.TaskID, runID, elapsedSec, inTok, outTok, cost)

	if execErr != nil {
		_ = s.store.FinishExecution(ctx, runID, lease.FencingToken, core.OutcomeError, execErr.Error(), core.TaskBlocked, `{"step":"blocked","reason":"adapter_exec_failed"}`)
		_ = s.store.AppendAudit(ctx, state.AuditRecord{
			AuditID: "aud_" + uuid.NewString()[:10], Actor: in.Actor, Action: in.ActionLabel, Target: task.TaskID, Result: "blocked", Message: execErr.Error(),
		})
		return SolveResult{}, execErr
	}

	diffRes, err := workspace.CollectDiff(ctx, ws, eff.WritePaths, eff.ProtectedPaths)
	if err != nil {
		_ = s.store.FinishExecution(ctx, runID, lease.FencingToken, core.OutcomeError, err.Error(), core.TaskBlocked, `{"step":"blocked","reason":"diff_policy_rejected"}`)
		_ = s.store.AppendAudit(ctx, state.AuditRecord{
			AuditID: "aud_" + uuid.NewString()[:10], Actor: in.Actor, Action: in.ActionLabel, Target: task.TaskID, Result: "denied", Message: err.Error(),
		})
		return SolveResult{}, err
	}

	ev, err := evidence.VerifyCandidate(ctx, evidence.VerifyInput{
		Validator:        s.validator,
		StateDir:         wsRoot,
		RepoRoot:         rep.RepoRoot,
		TaskID:           task.TaskID,
		RunID:            runID,
		BaseRev:          task.BaseRev,
		Candidate:        diffRes,
		SandboxBackend:   eff.Engine.Sandbox,
		SandboxImage:     eff.Engine.Image,
		Checks:           eff.Checks,
		TestPathPrefixes: inst.TestPathPrefixes,
		ReadyMinimum:     rep.CandidateManifest.Spec.Verification.ReadyMinimum,
		AllowDraft:       rep.CandidateManifest.Spec.Verification.AllowDraft,
	})
	if err != nil {
		_ = s.store.FinishExecution(ctx, runID, lease.FencingToken, core.OutcomeError, err.Error(), core.TaskBlocked, `{"step":"blocked","reason":"verifier_error"}`)
		return SolveResult{}, err
	}

	evID := "ev_" + uuid.NewString()[:10]
	evBytes, _ := json.Marshal(ev)
	_ = s.store.SaveEvidence(ctx, state.EvidenceRecord{
		EvidenceID: evID, TaskID: task.TaskID, RunID: runID, BaseRev: ev.Base, CandidateTree: ev.CandidateTree,
		EnvironmentRef: ev.EnvironmentRef, WitnessRef: ev.WitnessRef, Grade: ev.Grade, Disposition: ev.Disposition,
		Valid: ev.Disposition != core.DispositionBlocked, EvidenceJSON: string(evBytes),
	})
	_, _ = s.store.AppendTaskEvent(ctx, task.TaskID, rep.RepoID, runID, "evidence.graded", fmt.Sprintf(`{"grade":%q,"disposition":%q}`, ev.Grade, ev.Disposition))

	if latestGrant, gErr := s.store.GetGrant(ctx, task.GrantID); gErr != nil || latestGrant.Validity != core.GrantActive {
		_ = s.store.FinishExecution(ctx, runID, lease.FencingToken, core.OutcomeCancelled, "grant revoked prior to publication", core.TaskPaused, `{"step":"paused","reason":"grant_revoked"}`)
		return SolveResult{}, core.AuthDenied("grant_revoked", "task grant was revoked prior to delivery")
	}
	if ds, dErr := s.store.GetDaemonState(ctx); dErr == nil && ds.PausedAll {
		_ = s.store.FinishExecution(ctx, runID, lease.FencingToken, core.OutcomeCancelled, "paused prior to publication", core.TaskPaused, `{"step":"paused","reason":"global_pause"}`)
		return SolveResult{}, core.Blocked("service_paused", "global pause blocks delivery")
	}

	chk.BaseRev = ev.Base
	chk.EvidenceID = evID
	chk.Grade = ev.Grade
	chk.Disposition = ev.Disposition
	if ev.Disposition == core.DispositionBlocked {
		chk.Step = "blocked"
		chk.Reason = strings.Join(ev.Gaps, "; ")
		chkBytes, _ := json.Marshal(chk)
		_ = s.store.FinishExecution(ctx, runID, lease.FencingToken, core.OutcomeSuccess, "verification blocked", core.TaskBlocked, string(chkBytes))
		_ = s.store.AppendAudit(ctx, state.AuditRecord{
			AuditID: "aud_" + uuid.NewString()[:10], Actor: in.Actor, Action: in.ActionLabel, Target: task.TaskID, AfterRef: ev.CandidateTree, Result: "blocked", Message: chk.Reason,
		})
		return SolveResult{}, core.Blocked("verification_blocked", chk.Reason)
	}

	outDir := in.OutputDir
	if outDir == "" {
		outDir = filepath.Join(s.homeDir, "bundles", task.TaskID)
	}
	bundle, err := delivery.ExportLocalBundle(ctx, s.store, delivery.LocalExportInput{
		OutputDir: outDir, Task: task, Evidence: ev, Patch: diffRes.Patch, ChangedFiles: diffRes.ChangedFiles,
		Summary: adapterRes.Summary, CheckCommand: describeCheckCommands(eff.Checks),
	})
	if err != nil {
		_ = s.store.FinishExecution(ctx, runID, lease.FencingToken, core.OutcomeError, err.Error(), core.TaskBlocked, `{"step":"blocked","reason":"delivery_failed"}`)
		return SolveResult{}, err
	}

	_, _ = s.store.Artifacts().PutBytes(ctx, task.TaskID, "patch", "patch.diff", []byte(diffRes.Patch))
	_, _ = s.store.Artifacts().PutBytes(ctx, task.TaskID, "evidence", "evidence.json", evBytes)

	chk.Step = "exported"
	chk.BundleDir = bundle.OutputDir
	chkBytes, _ := json.Marshal(chk)
	if err := s.store.FinishExecution(ctx, runID, lease.FencingToken, core.OutcomeSuccess, adapterRes.Summary, core.TaskTerminal, string(chkBytes)); err != nil {
		return SolveResult{}, err
	}
	_ = s.store.AppendAudit(ctx, state.AuditRecord{
		AuditID: "aud_" + uuid.NewString()[:10], Actor: in.Actor, Action: in.ActionLabel, Target: task.TaskID,
		BeforeRef: task.BaseRev, AfterRef: ev.CandidateTree, Result: string(ev.Disposition),
		Message: fmt.Sprintf("grade=%s engine=%s bundle=%s", ev.Grade, eff.Agent.Engine, bundle.OutputDir),
	})

	finalTask, _ := s.store.GetTask(ctx, task.TaskID)
	return SolveResult{
		Task:     finalTask,
		RunID:    runID,
		Evidence: ev,
		Bundle:   bundle,
	}, nil
}

// Status returns registered repository state and durable task history.
func (s *Service) Status(ctx context.Context, repoRoot string) (StatusResult, error) {
	res := StatusResult{HomeDir: s.homeDir}
	var repoID string
	if repoRoot != "" {
		if rep, err := inventory.DiscoverRepository(ctx, inventory.DiscoverInput{RepoRoot: repoRoot, Validator: s.validator}); err == nil {
			repoID = rep.RepoID
			if rec, err := s.store.GetRepository(ctx, repoID); err == nil {
				res.Repository = &rec
			}
		}
	}
	tasks, err := s.store.ListTasks(ctx, repoID, 50)
	if err != nil {
		return res, err
	}
	res.Tasks = tasks
	for _, t := range tasks {
		if ev, err := s.store.LatestEvidence(ctx, t.TaskID); err == nil {
			res.Evidence = append(res.Evidence, ev)
		}
	}
	return res, nil
}

// PrepareLocalSolve validates policy/endpoint and creates or reuses the canonical local task without running execution yet.
func (s *Service) PrepareLocalSolve(ctx context.Context, in SolveInput) (state.TaskRecord, bool, error) {
	if ds, err := s.store.GetDaemonState(ctx); err == nil && ds.PausedAll {
		return state.TaskRecord{}, false, core.Blocked("service_paused", "global admission is paused")
	}
	inst, hasInst, err := s.loadInstallation()
	if err != nil {
		return state.TaskRecord{}, false, err
	}
	if !hasInst {
		return state.TaskRecord{}, false, core.MissingCapability("installation_config_missing", fmt.Sprintf("missing %s/installation.yaml", s.homeDir))
	}
	rep, err := s.Init(ctx, in.RepoRoot, "", false)
	if err != nil {
		return state.TaskRecord{}, false, err
	}
	eff, err := policy.ResolveEffectivePolicy(rep.CandidateManifest, in.AgentName, inst)
	if err != nil {
		return state.TaskRecord{}, false, err
	}
	actor := in.Actor
	if actor == "" {
		actor = s.currentActor()
	}
	if len(eff.TrustedActors) > 0 && !containsStr(eff.TrustedActors, actor) {
		return state.TaskRecord{}, false, core.AuthDenied("untrusted_actor", fmt.Sprintf("actor %q is not in trustedActors", actor))
	}
	localText := in.LocalText
	if in.FilePath == "" && localText == "" && in.BareTarget != "" {
		if digitsOnlyRe.MatchString(in.BareTarget) {
			if rep.CandidateManifest.Spec.Source == "local" {
				return state.TaskRecord{}, false, core.InvalidInput("numeric_requires_local_flag", "bare numeric argument requires --local when source=local, or pass --file PATH")
			}
			return state.TaskRecord{}, false, core.MissingCapability("github_unconfigured", "GitHub issue retrieval is not configured; use --file PATH or --local TEXT")
		}
		localText = in.BareTarget
	}
	task, created, err := sources.IngestLocalTask(ctx, s.store, s.clock, sources.LocalTaskInput{
		RepoID: rep.RepoID, BaseRev: rep.BaseRev, Actor: actor, Policy: eff, FilePath: in.FilePath, LocalText: localText,
	})
	if err != nil {
		return state.TaskRecord{}, false, err
	}
	_, _ = s.store.AppendTaskEvent(ctx, task.TaskID, rep.RepoID, "", "task.authorized", `{"state":"authorized"}`)
	return task, created, nil
}

// Logs returns the task snapshot and redacted audit trail.
func (s *Service) Logs(ctx context.Context, taskID string) (LogsResult, error) {
	if taskID == "" {
		return LogsResult{}, core.InvalidInput("missing_task_id", "task ID is required")
	}
	t, err := s.store.GetTask(ctx, taskID)
	if err != nil {
		return LogsResult{}, err
	}
	audits, err := s.store.ListAudit(ctx, taskID, 100)
	if err != nil {
		return LogsResult{}, err
	}
	return LogsResult{Task: t, Audit: audits}, nil
}

func (s *Service) selectAdapter(binding policy.EngineBinding) (engines.Adapter, error) {
	switch binding.AdapterType {
	case "executable":
		var ro []string
		if len(binding.Command) > 1 && strings.HasSuffix(binding.Command[1], ".py") {
			ro = append(ro, filepath.Dir(binding.Command[1]))
		}
		return engines.NewExecutableAdapter(s.validator, ro), nil
	case "codex":
		return engines.NewCodexAdapter(s.validator), nil
	default:
		return nil, core.MissingCapability("unsupported_adapter_type", fmt.Sprintf("unsupported engine adapterType %q", binding.AdapterType))
	}
}

func describeCheckCommands(checks map[string]policy.CheckBinding) string {
	var parts []string
	for name, cb := range checks {
		parts = append(parts, name+": "+strings.Join(cb.Argv, " "))
	}
	return strings.Join(parts, "; ")
}

func containsStr(slice []string, target string) bool {
	for _, s := range slice {
		if s == target {
			return true
		}
	}
	return false
}

var nonRefCharRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

func sanitizeContextRef(s string) string {
	s = nonRefCharRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "task-ref"
	}
	if len(s) > 96 {
		s = s[:96]
	}
	return s
}

var _ = errors.Is
