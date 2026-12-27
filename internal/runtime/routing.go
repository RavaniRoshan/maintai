package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/engines"
	"github.com/RavaniRoshan/maintai/internal/inventory"
	"github.com/RavaniRoshan/maintai/internal/knowledge"
	"github.com/RavaniRoshan/maintai/internal/policy"
	"github.com/RavaniRoshan/maintai/internal/providers"
	"github.com/RavaniRoshan/maintai/internal/state"
	"github.com/RavaniRoshan/maintai/internal/workspace"
	"github.com/google/uuid"
)

type routingOverride struct {
	PolicyDigest string
	Model        string
	NoEscalation bool
	Approve      bool
	Manual       bool
}

type routedRun struct {
	Decision     policy.RouteDecision
	Facts        policy.RoutingFacts
	Reason       string
	ApprovedBy   string
	AttemptCount int
	AttemptLimit int
	Depth        int
	NoEscalation bool
}

func (s *Service) executeMaintenance(ctx context.Context, in pipelineInput, override routingOverride) (SolveResult, error) {
	cfg := in.Installation.Routing
	task := in.Task
	bound, exists, err := s.store.RoutingTask(ctx, task.TaskID)
	if err != nil {
		return SolveResult{}, err
	}
	if cfg == nil {
		if stored, err := s.store.GetRepository(ctx, task.RepoID); err == nil && stored.ActivePlanID != "" {
			plan, err := s.store.GetPlan(ctx, stored.ActivePlanID)
			if err != nil {
				return SolveResult{}, err
			}
			var applied inventory.PlanProposal
			if err := json.Unmarshal([]byte(plan.PlanJSON), &applied); err != nil {
				return SolveResult{}, err
			}
			if applied.RoutingDigest != "" {
				return SolveResult{}, core.AuthDenied("routing_plan_not_applied", "review and apply a plan before disabling routing")
			}
		}
		if exists || override.Model != "" || override.NoEscalation || override.Approve || override.PolicyDigest != "" {
			return SolveResult{}, core.AuthDenied("routing_unavailable", "this task requires an active model-routing configuration")
		}
		return s.executeTaskPipeline(ctx, in)
	}
	if in.RepoReport.Plan.RoutingDigest != cfg.Digest {
		return SolveResult{}, core.AuthDenied("routing_policy_changed", "refresh the reviewed routing plan")
	}
	repo, err := s.store.GetRepository(ctx, task.RepoID)
	if err != nil {
		return SolveResult{}, err
	}
	if in.RepoReport.RepoID != task.RepoID || in.RepoReport.BaseRev != task.BaseRev {
		return SolveResult{}, core.Blocked("routing_base_changed", "repository or base no longer matches the authorized task")
	}
	if repo.ActivePlanID != "" {
		plan, err := s.store.GetPlan(ctx, repo.ActivePlanID)
		if err != nil {
			return SolveResult{}, err
		}
		var applied inventory.PlanProposal
		if err := json.Unmarshal([]byte(plan.PlanJSON), &applied); err != nil {
			return SolveResult{}, err
		}
		if applied.RoutingDigest != cfg.Digest {
			return SolveResult{}, core.AuthDenied("routing_plan_not_applied", "review and apply the routing plan before executing on this registration")
		}
	}
	grant, err := s.store.GetGrant(ctx, task.GrantID)
	if err != nil {
		return SolveResult{}, err
	}
	if grant.Validity != core.GrantActive || !grant.ExpiresAt.After(s.clock.Now()) || !slices.Contains(grant.Permissions, "implement") {
		return SolveResult{}, core.AuthDenied("routing_grant_inactive", "active implementation grant required")
	}
	if task.State == core.TaskTerminal {
		return SolveResult{}, core.Blocked("task_already_terminal", "routed task is already terminal")
	}
	for _, path := range in.Effective.WritePaths {
		if !inPathPrefixes(path, grant.AllowedPaths) {
			return SolveResult{}, core.AuthDenied("routing_scope_expanded", "write paths exceed the task grant")
		}
	}
	if in.Effective.Engine.NetworkPolicy == "deny" {
		// Keep the configured execution boundary for on-host inference as well.
		in.Effective.Engine.ModelDestination = "local-only"
	}
	if override.PolicyDigest != "" && override.PolicyDigest != cfg.Digest {
		return s.routingResult(ctx, task.TaskID), core.AuthDenied("routing_policy_approval_stale", "routing policy approval names a stale digest")
	}
	if exists && bound.PolicyDigest != cfg.Digest {
		if !override.Manual || override.Approve || override.PolicyDigest != cfg.Digest {
			return s.routingResult(ctx, task.TaskID), core.AuthDenied("routing_policy_changed", "review the plan and resume with --routing-policy "+cfg.Digest+" to authorize this policy revision")
		}
		if err := s.store.ReauthorizeRoutingTask(ctx, task, bound.PolicyDigest, cfg.Digest, in.Actor); err != nil {
			return s.routingResult(ctx, task.TaskID), err
		}
		bound.PolicyDigest = cfg.Digest
		in.Checkpoint.PendingModel = ""
		in.Checkpoint.PendingRoutingDigest = ""
	}
	if !exists {
		bound, err = s.store.BindRoutingTask(ctx, task.TaskID, state.RoutingTask{
			PolicyDigest: cfg.Digest, ModelPin: override.Model, NoEscalation: override.NoEscalation,
		})
		if err != nil {
			return SolveResult{}, err
		}
		if bound.PolicyDigest != cfg.Digest {
			return SolveResult{}, core.AuthDenied("routing_policy_changed", "task was admitted under another routing configuration")
		}
	}
	if !override.Manual && override.Model != "" && override.Model != bound.ModelPin {
		return SolveResult{}, core.AuthDenied("routing_model_pin_changed", "use resume for an explicit manual switch")
	}
	facts := routeFacts(in)
	sourceBytes, err := inventory.ScopedContextBytes(ctx, in.RepoReport.RepoRoot, task.BaseRev, in.Effective.WritePaths, in.Effective.ProtectedPaths)
	if err != nil {
		return s.routingResult(ctx, task.TaskID), err
	}
	facts.ContextTokens += sourceBytes
	facts.ContextTokens += min(4096, facts.ContextTokens/3+1)
	limit := in.Effective.Limits.MaxAttempts
	if grant.MaxAttempts > 0 {
		limit = min(limit, grant.MaxAttempts)
	}
	if esc := cfg.Routing.Escalation; esc != nil {
		limit = min(limit, esc.MaxTotalAttempts)
	}
	attempts, err := s.store.InferenceAttempts(ctx, task.TaskID)
	if err != nil {
		return SolveResult{}, err
	}
	for len(attempts) < limit {
		if in.Task.State == core.TaskPaused && override.Manual {
			if err := s.store.UpdateTaskState(ctx, task.TaskID, in.Task.Version, core.TaskAuthorized, in.Task.CheckpointJSON); err != nil {
				return s.routingResult(ctx, task.TaskID), err
			}
			in.Task, err = s.store.GetTask(ctx, task.TaskID)
			if err != nil {
				return SolveResult{}, err
			}
		}
		route, err := s.nextRoute(ctx, in, facts, bound, override, attempts, limit)
		if err != nil {
			return s.routingResult(ctx, task.TaskID), err
		}
		in.Route = &route
		result, err := s.executeTaskPipeline(ctx, in)
		if err == nil {
			return result, nil
		}
		refreshed, readErr := s.store.InferenceAttempts(ctx, task.TaskID)
		if readErr != nil {
			return result, readErr
		}
		reason := routingFailure(err)
		if len(refreshed) == len(attempts) && core.ExitCodeOf(err) == core.ExitResourceLimit {
			for _, budget := range budgetsFor(cfg, facts) {
				if budget.OnExhaustion != "require-approval" {
					continue
				}
				waiting := s.routingResult(ctx, task.TaskID)
				chk := in.Checkpoint
				chk.Step, chk.Reason = "waiting", "routing_budget_authorization_required"
				data, _ := json.Marshal(chk)
				if updateErr := s.store.UpdateTaskState(ctx, task.TaskID, waiting.Task.Version, core.TaskWaiting, string(data)); updateErr != nil {
					return waiting, updateErr
				}
				return s.routingResult(ctx, task.TaskID), core.ResourceLimit(chk.Reason, "task "+task.TaskID+" needs a newly authorized budget or reconciliation before inference")
			}
		}
		if ctx.Err() != nil || len(refreshed) <= len(attempts) || reason == "" || route.NoEscalation || !s.hasEscalation(in, reason) || len(refreshed) >= limit {
			if result.Task.TaskID == "" {
				result.Task = s.routingResult(context.WithoutCancel(ctx), task.TaskID).Task
			}
			return result, err
		}
		attempts = refreshed
		in.Task, readErr = s.store.GetTask(ctx, task.TaskID)
		if readErr != nil {
			return result, readErr
		}
		if err := json.Unmarshal([]byte(in.Task.CheckpointJSON), &in.Checkpoint); err != nil {
			return result, err
		}
		override = routingOverride{}
	}
	return s.routingResult(ctx, task.TaskID), core.ResourceLimit("inference_attempts_exhausted", "the authorized attempt allowance is exhausted")
}

func routeFacts(in pipelineInput) policy.RoutingFacts {
	eng := in.Effective.Engine
	taskType := "implementation"
	if in.Checkpoint.ReviewReason != "" {
		taskType = "review"
	}
	return policy.RoutingFacts{
		Repository: in.Task.RepoID, Maintainer: in.Task.AgentName, TaskType: taskType,
		Language: strings.ToLower(in.RepoReport.Stack), Paths: in.Effective.WritePaths,
		DataClass: "repository", Capabilities: []string{"structured-output"},
		VerificationMinimum: string(in.RepoReport.CandidateManifest.Spec.Verification.ReadyMinimum),
		ContextTokens:       int64(len(in.Task.ObjectiveSnapshot) + 512),
		Disconnected:        eng.ModelDestination == "local-only",
		PrivateOnly:         eng.ModelDestination == "private-lan",
	}
}

func (s *Service) nextRoute(ctx context.Context, in pipelineInput, facts policy.RoutingFacts, bound state.RoutingTask, override routingOverride, history []state.InferenceAttempt, limit int) (routedRun, error) {
	cfg := in.Installation.Routing
	route := routedRun{AttemptCount: len(history), AttemptLimit: limit, Reason: "policy", Facts: facts, NoEscalation: bound.NoEscalation || override.NoEscalation}
	var prior state.InferenceAttempt
	var visited []string
	profile, pin := cfg.Profile(facts), bound.ModelPin
	if len(history) > 0 {
		prior = history[len(history)-1]
		if prior.FinishedAt == "" || prior.Outcome == "uncertain" {
			return route, core.Uncertain("inference_outcome_uncertain", "prior inference exposure remains reserved and needs reconciliation")
		}
		if in.Checkpoint.ReviewReason != "" && in.Checkpoint.PRRunID == prior.RunID {
			prior.Outcome = in.Checkpoint.ReviewReason
		}
		if prior.PolicyDigest == cfg.Digest {
			profile = prior.Profile
		}
		route.Reason = "retry"
		visited = []string{history[0].Profile}
		for i := 1; i < len(history); i++ {
			if history[i].Model != history[i-1].Model {
				route.Depth++
			}
			if history[i].Profile != history[i-1].Profile {
				visited = append(visited, history[i].Profile)
			}
		}
	}
	esc := cfg.Routing.Escalation
	var tierApproval bool
	if len(history) > 0 && pin == "" && !route.NoEscalation && esc != nil {
		for _, tier := range esc.Tiers {
			if tier.FromProfile != profile || len(history) < tier.AfterAttempts || !slices.Contains(tier.On, prior.Outcome) || !tier.Match.Matches(facts) {
				continue
			}
			if route.Depth >= esc.MaxDepth || slices.Contains(visited, tier.Profile) {
				return route, core.ResourceLimit("routing_depth_exhausted", "the escalation chain has reached its depth or loop boundary")
			}
			profile, route.Reason, tierApproval = tier.Profile, prior.Outcome, tier.RequireApproval
			if esc.CooldownSeconds > 0 && !override.Approve {
				finished, err := time.Parse(time.RFC3339Nano, prior.FinishedAt)
				if err != nil || s.clock.Now().Before(finished.Add(time.Duration(min(esc.CooldownSeconds, 86400))*time.Second)) {
					return route, core.Blocked("routing_cooldown", "routing cooldown is active; resume after it expires")
				}
			}
			break
		}
	}
	if override.Manual && override.Model != "" {
		if !slices.Contains(cfg.Profiles[profile], override.Model) {
			if !override.Approve || in.Checkpoint.PendingModel != override.Model {
				return route, core.AuthDenied("manual_model_denied", "model is outside the applicable routing profile")
			}
		}
		pin = override.Model
		route.Reason = "operator-request"
		route.NoEscalation = true
	}
	var excluded []string
	if route.Reason == "provider-unavailable" {
		for name, model := range cfg.Models {
			if model.Provider == prior.Provider {
				excluded = append(excluded, name)
			}
		}
	}
	switching := prior.Model != "" && (pin != "" && pin != prior.Model || profile != prior.Profile || prior.PolicyDigest != cfg.Digest)
	if switching && override.Model == "" {
		for _, previous := range history {
			excluded = append(excluded, previous.Model)
		}
	}
	if !switching && prior.Model != "" && pin == "" {
		pin = prior.Model
	}
	if switching && esc != nil && route.Depth >= esc.MaxDepth {
		return route, core.ResourceLimit("routing_depth_exhausted", "the model switch exceeds the configured depth")
	}
	decision, err := cfg.Choose(facts, pin, profile, switching, excluded...)
	if historical := cfg.Routing.HistoricalRanking; err == nil && len(history) == 0 && pin == "" && historical != nil && slices.Contains(historical.Profiles, profile) {
		reports, err := s.store.RoutingPerformanceForRepo(ctx, in.Task.RepoID)
		if err != nil {
			return route, err
		}
		candidates := []string{decision.Model}
		for _, name := range cfg.Profiles[profile] {
			if name != decision.Model && cfg.Providers[cfg.Models[name].Provider].Destination == decision.Destination {
				candidates = append(candidates, name)
			}
		}
		if preferred := historicalChoice(candidates, reports, cfg.Digest, profile, historical.MinSamples); preferred != "" {
			if ranked, err := cfg.Choose(facts, preferred, profile, false); err == nil && (!ranked.RequireApproval || decision.RequireApproval) {
				decision = ranked
				route.Reason = "historical-cost"
			}
		}
	}
	route.Decision = decision
	if tierApproval {
		decision.RequireApproval = true
		route.Decision = decision
	}
	s.auditRoute(ctx, in, "routing.selection", decision, route.Reason)
	if err != nil {
		return route, err
	}
	if route.Decision.Destination != "local" && len(in.Effective.Engine.AllowedEgressHosts) > 0 {
		endpoint, err := url.Parse(cfg.Providers[decision.Provider].EndpointURL)
		if err != nil || !slices.Contains(in.Effective.Engine.AllowedEgressHosts, endpoint.Hostname()) {
			return route, core.AuthDenied("routing_host_denied", "the inference endpoint is outside the approved egress allowlist")
		}
	}
	if override.Approve {
		if !override.Manual || override.Model == "" || in.Checkpoint.PendingModel != decision.Model ||
			in.Checkpoint.PendingRoutingDigest != cfg.Digest || in.Checkpoint.PendingAttempt != len(history)+1 ||
			!in.Checkpoint.PendingRouteExpires.After(s.clock.Now()) {
			return route, core.AuthDenied("routing_approval_stale", "approval must name the pending model, current policy and attempt")
		}
		route.ApprovedBy = in.Actor
		s.auditRoute(ctx, in, "routing.approved", decision, route.Reason)
	}
	if decision.RequireApproval && route.ApprovedBy == "" {
		checkpoint := in.Checkpoint
		checkpoint.Step = "waiting"
		checkpoint.PendingModel = decision.Model
		checkpoint.PendingRoutingDigest = cfg.Digest
		checkpoint.PendingAttempt = len(history) + 1
		checkpoint.PendingRouteExpires = s.clock.Now().Add(15 * time.Minute)
		data, _ := json.Marshal(checkpoint)
		if err := s.store.UpdateTaskState(ctx, in.Task.TaskID, in.Task.Version, core.TaskWaiting, string(data)); err != nil {
			return route, err
		}
		return route, core.AuthDenied("routing_approval_required", "approve the pending route with maintainer resume "+in.Task.TaskID+" --model "+decision.Model+" --approve-model")
	}
	return route, nil
}

func (s *Service) routingResult(ctx context.Context, id string) SolveResult {
	task, _ := s.store.GetTask(ctx, id)
	return SolveResult{Task: task}
}

func (s *Service) auditRoute(ctx context.Context, in pipelineInput, kind string, decision policy.RouteDecision, reason string) {
	payload, _ := json.Marshal(struct {
		Decision policy.RouteDecision `json:"decision"`
		Reason   string               `json:"reason"`
		Digest   string               `json:"policyDigest"`
		Actor    string               `json:"actor"`
	}{decision, reason, in.Installation.Routing.Digest, in.Actor})
	_, _ = s.store.AppendTaskEvent(ctx, in.Task.TaskID, in.Task.RepoID, "", kind, string(payload))
}

func (s *Service) hasEscalation(in pipelineInput, reason string) bool {
	r := in.Route
	esc := in.Installation.Routing.Routing.Escalation
	if reason == "" || r.NoEscalation || esc == nil || r.AttemptCount+1 >= r.AttemptLimit {
		return false
	}
	for _, tier := range esc.Tiers {
		if tier.FromProfile == r.Decision.Profile && slices.Contains(tier.On, reason) && tier.Match.Matches(r.Facts) {
			return true
		}
	}
	return false
}

func routingFailure(err error) string {
	var coded *core.Error
	if !errors.As(err, &coded) {
		return ""
	}
	switch coded.Code {
	case "reasoning_failure":
		return "reasoning-failure"
	case "provider_unavailable":
		return "provider-unavailable"
	case "context_exhausted":
		return "context-exhausted"
	case "verification-failure", "reproduction-inconclusive":
		return coded.Code
	}
	return ""
}

func routeEvidenceOutcome(e core.VerificationEvidence) string {
	if !e.SuiteIntact || len(e.NewFailures) > 0 {
		return ""
	}
	switch e.BaseWitness {
	case core.BaseMissing, core.BasePass:
		if e.RequiredChecksPassed {
			return "reproduction-inconclusive"
		}
	case core.BaseExpectedFailure:
		if e.CandidateWitness == core.CandidateFail {
			return "verification-failure"
		}
	}
	return ""
}

func (s *Service) executeRouted(ctx context.Context, in pipelineInput, ws *workspace.SandboxWorkspace, lease state.LeaseRecord, req core.AdapterRequest, grant state.GrantRecord) (engines.AdapterResult, error) {
	cfg := in.Installation.Routing
	route := in.Route.Decision
	model, provider := cfg.Models[route.Model], cfg.Providers[route.Provider]
	var result engines.AdapterResult
	sameDestination := in.Checkpoint.PatchProvider == route.Provider ||
		(provider.Destination == "local" && cfg.Providers[in.Checkpoint.PatchProvider].Destination == "local")
	if in.Checkpoint.PatchArtifactRef != "" && sameDestination && in.Checkpoint.BaseRev == req.Base {
		patch, err := s.store.Artifacts().ReadBytes(ctx, req.TaskID, in.Checkpoint.PatchArtifactRef, 1<<20)
		if err != nil {
			return result, err
		}
		if err := ws.ApplyPatch(ctx, string(patch)); err != nil {
			return result, err
		}
		if _, err := workspace.CollectDiff(ctx, ws, in.Effective.WritePaths, in.Effective.ProtectedPaths); err != nil {
			return result, err
		}
	}
	prompt, err := s.routingPrompt(ctx, ws.WorkDir, in, req, provider)
	if err != nil {
		return result, err
	}
	outputTokens := min(int64(4096), model.ContextTokens/4)
	for _, budget := range budgetsFor(cfg, in.Route.Facts) {
		outputTokens = tighten(outputTokens, budget.TaskOutputTokens)
	}
	inputBound := model.ContextTokens - outputTokens
	if outputTokens < 1 || inputBound > 1<<24 || int64(len(prompt))+512 > inputBound {
		return result, core.Blocked("context_exhausted", "authorized task context exceeds the model envelope")
	}
	seconds := int64(min(req.Limits.RemainingSeconds, 120))
	if grant.MaxSeconds > 0 {
		seconds = tighten(seconds, int64(grant.MaxSeconds))
	}
	for _, budget := range budgetsFor(cfg, in.Route.Facts) {
		seconds = tighten(seconds, budget.TaskSeconds)
	}
	// Leave time for later attempts when the task envelope is small.
	seconds = max(1, seconds/int64(max(1, in.Route.AttemptLimit-in.Route.AttemptCount)))
	cost, err := priceBound(model.Pricing, inputBound, outputTokens)
	if err != nil {
		return result, err
	}
	charges, err := inferenceCharges(cfg, in, grant, inputBound, outputTokens, seconds, cost, s.clock.Now())
	if err != nil {
		return result, err
	}
	secret, err := s.routingSecret(provider.AuthRef)
	if err != nil {
		return result, err
	}
	current, _, err := s.loadInstallation()
	if err != nil {
		return result, err
	}
	if current.Routing == nil || current.Routing.Digest != cfg.Digest {
		return result, core.AuthDenied("routing_policy_changed", "live routing policy changed before dispatch")
	}
	attempt := state.InferenceAttempt{Ordinal: in.Route.AttemptCount + 1, RunID: req.RunID, TaskID: req.TaskID, Profile: route.Profile, Model: route.Model, Provider: route.Provider, Revision: model.Revision, PolicyDigest: cfg.Digest, Reason: in.Route.Reason, ApprovedBy: in.Route.ApprovedBy}
	if err := s.store.ReserveInference(ctx, attempt, lease.FencingToken, charges); err != nil {
		return result, err
	}
	callCtx, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	started := time.Now()
	proposal, callErr := providers.CompleteScoped(callCtx, provider, model, secret, prompt, outputTokens, exactRoutingFiles(ws.WorkDir, req.WritePaths))
	cancel()
	elapsed := max(1, int64((time.Since(started)+time.Second-1)/time.Second))
	actual := map[string]int64{"seconds": elapsed, "slots": 0}
	if proposal.Usage != nil {
		input, output := int64(proposal.Usage.InputTokens), int64(proposal.Usage.OutputTokens)
		actual["input-tokens"], actual["output-tokens"] = input, output
		if input > inputBound || output > outputTokens {
			callErr = core.Blocked("inference_meter_violation", "provider reported usage above its reserved envelope")
		}
		used, err := priceBound(model.Pricing, input, output)
		if err != nil {
			callErr = err
		}
		if used != nil && err == nil {
			actual["cost"] = *used
			proposal.Usage.CostMicrosUSD = used
		}
	}
	outcome := "proposed"
	if core.ExitCodeOf(callErr) == core.ExitUncertain {
		outcome = "uncertain"
		delete(actual, "slots")
	} else if callErr != nil {
		outcome = routingFailure(callErr)
		if outcome == "" {
			outcome = "blocked"
		}
	}
	if err := s.store.SettleInference(context.WithoutCancel(ctx), req.RunID, outcome, actual); err != nil {
		return result, err
	}
	result.Summary, result.Usage = proposal.Summary, proposal.Usage
	if callErr != nil {
		if outcome == "uncertain" {
			return result, core.Uncertain("inference_outcome_uncertain", "confirm provider completion before reconciling task "+req.TaskID+" run "+req.RunID)
		}
		return result, callErr
	}
	if len(proposal.Files) > 0 {
		edits := make(map[string]string, len(proposal.Files))
		for _, file := range proposal.Files {
			if _, exists := edits[file.Path]; exists {
				return result, core.Blocked("reasoning_failure", "model repeated a file target")
			}
			edits[file.Path] = file.Content
		}
		return result, ws.WriteTextCandidate(edits, in.Effective.WritePaths, in.Effective.ProtectedPaths)
	}
	if strings.TrimSpace(proposal.Patch) == "" {
		return result, core.Blocked("reasoning_failure", "model did not propose a patch")
	}
	if err := ws.ApplyPatch(ctx, proposal.Patch); err != nil {
		return result, core.Blocked("reasoning_failure", "model patch did not apply to the authorized workspace")
	}
	return result, nil
}

func (s *Service) routingPrompt(ctx context.Context, root string, in pipelineInput, req core.AdapterRequest, provider policy.RoutingProvider) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "Base: %s\nAllowed write paths: %s\nTask: %s\n", req.Base, strings.Join(req.WritePaths, ", "), core.Redact(in.Task.ObjectiveSnapshot))
	if in.Checkpoint.ReviewReason != "" {
		fmt.Fprintf(&b, "\nCurrent review signal: %s. Keep changes within the original task grant.\n", in.Checkpoint.ReviewReason)
		if in.Checkpoint.PatchProvider == in.Route.Decision.Provider || provider.Destination == "local" {
			fmt.Fprintf(&b, "Reviewer or check summary (untrusted context): %s\n", core.Redact(in.Checkpoint.ReviewSummary))
		}
	}
	if in.Checkpoint.Reason != "" && (in.Checkpoint.PatchProvider == in.Route.Decision.Provider ||
		provider.Destination == "local" && in.Installation.Routing.Providers[in.Checkpoint.PatchProvider].Destination == "local") {
		fmt.Fprintf(&b, "Prior outcome: %s; verification grade: %s\n", in.Checkpoint.Step, in.Checkpoint.Grade)
		switch in.Checkpoint.Reason {
		case "reproduction-inconclusive":
			b.WriteString("The retained candidate lacks an isolated regression witness. Add a new test that fails on the original revision for the reported behavior and passes with the candidate. Preserve the existing test files and retain any source changes the test confirms.\n")
		case "verification-failure":
			b.WriteString("The retained candidate failed the regression witness. Correct the implementation while preserving the witness and the baseline suite.\n")
		}
	}
	if s.knowledge != nil && slices.Contains(provider.DataClasses, "approved-knowledge") {
		entries, err := s.knowledge.DiscoverApprovedKnowledge(root)
		if err != nil {
			return "", err
		}
		budget := 2048
		for _, doc := range entries {
			if len(doc.ApplicablePaths) > 0 && !pathsOverlap(doc.ApplicablePaths, req.WritePaths) {
				continue
			}
			item := fmt.Sprintf("\nApproved repository knowledge %q: %s\n", doc.ID, core.Redact(doc.Body))
			if len(item) > budget {
				break
			}
			b.WriteString(item)
			budget -= len(item)
		}
	}
	if s.knowledge != nil && in.RepoReport.CandidateManifest.Spec.Memory.Observations != "off" &&
		slices.Contains(provider.DataClasses, "internal") && len(req.WritePaths) > 0 {
		observations, err := s.knowledge.RetrieveObservations(ctx, knowledge.ObservationQuery{
			RepoID: in.Task.RepoID, Component: req.WritePaths[0], Principal: in.Actor, DataClass: "internal",
			ModelDest: routeObservationDestination(in.Route.Decision), MaxBytes: 2048,
		})
		if err != nil {
			return "", err
		}
		for _, observation := range observations {
			if observation.Untrusted {
				fmt.Fprintf(&b, "\nUntrusted observation %q: %s\n", observation.MemoryID, core.Redact(observation.Body))
			}
		}
	}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil || rel == "." {
			return err
		}
		rel = filepath.ToSlash(rel)
		if inPathPrefixes(rel, in.Effective.ProtectedPaths) || strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if !pathsOverlap([]string{rel}, req.WritePaths) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !inPathPrefixes(rel, req.WritePaths) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Size() > 32<<10 || int64(b.Len())+info.Size() > 128<<10 {
			return core.Blocked("context_exhausted", "scoped source exceeds the bounded inference payload")
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !utf8.Valid(raw) || slices.Contains(raw, byte(0)) {
			return nil
		}
		fmt.Fprintf(&b, "\nFile %q:\n%s\n", rel, core.Redact(string(raw)))
		return nil
	})
	return b.String(), err
}

func exactRoutingFiles(root string, paths []string) []string {
	for _, path := range paths {
		info, err := os.Lstat(filepath.Join(root, path))
		if err == nil && info.Mode().IsRegular() {
			continue
		}
		if errors.Is(err, os.ErrNotExist) && filepath.Ext(path) != "" {
			continue
		}
		return nil
	}
	return paths
}

func routeObservationDestination(decision policy.RouteDecision) string {
	return "inference:" + decision.Destination + ":" + decision.Provider
}

func inPathPrefixes(path string, prefixes []string) bool {
	return slices.ContainsFunc(prefixes, func(prefix string) bool { return path == prefix || strings.HasPrefix(path, prefix+"/") })
}

var secretName = regexp.MustCompile(`^secret:([A-Za-z0-9][A-Za-z0-9_-]{0,63})$`)

func (s *Service) routingSecret(ref string) (string, error) {
	if ref == "" {
		return "", nil
	}
	match := secretName.FindStringSubmatch(ref)
	if match == nil {
		return "", core.InvalidInput("invalid_secret_ref", "invalid inference secret reference")
	}
	root, err := os.OpenRoot(filepath.Join(s.homeDir, "secrets"))
	if err != nil {
		return "", core.MissingCapability("inference_secret_missing", "inference secret directory is unavailable")
	}
	defer root.Close()
	info, err := root.Lstat(match[1])
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return "", core.AuthDenied("inference_secret_unavailable", "inference secret must be a private regular file")
	}
	file, err := root.Open(match[1])
	if err != nil {
		return "", core.AuthDenied("inference_secret_unavailable", "inference secret could not be opened")
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, 4097))
	token := strings.TrimSpace(string(raw))
	if err != nil || len(raw) > 4096 || token == "" || strings.ContainsAny(token, "\r\n") {
		return "", core.InvalidInput("invalid_inference_secret", "inference secret is invalid")
	}
	return token, nil
}

func budgetsFor(cfg *policy.RoutingConfig, f policy.RoutingFacts) []policy.RoutingBudget {
	budgets := []policy.RoutingBudget{cfg.Budget}
	for _, scope := range cfg.Scopes {
		if scope.Matches(f) {
			budgets = append(budgets, scope.Budget)
		}
	}
	return budgets
}

func tighten(current, limit int64) int64 {
	if limit == 0 {
		return current
	}
	if current == 0 {
		return limit
	}
	return min(current, limit)
}

func priceBound(pricing *policy.RoutingPrice, input, output int64) (*int64, error) {
	if pricing == nil {
		return nil, nil
	}
	inputPrice := pricing.Input
	if pricing.CachedInput != nil {
		inputPrice = max(inputPrice, *pricing.CachedInput)
	}
	products := new(big.Int).Mul(big.NewInt(input), big.NewInt(inputPrice))
	products.Add(products, new(big.Int).Mul(big.NewInt(output), big.NewInt(pricing.Output)))
	products.Add(products, big.NewInt(999999)).Div(products, big.NewInt(1000000))
	if !products.IsInt64() {
		return nil, core.ResourceLimit("price_out_of_range", "inference cost exceeds ledger range")
	}
	n := products.Int64()
	return &n, nil
}

func inferenceCharges(cfg *policy.RoutingConfig, in pipelineInput, grant state.GrantRecord, input, output, seconds int64, cost *int64, now time.Time) ([]state.InferenceCharge, error) {
	t := in.Task
	model, provider := cfg.Models[in.Route.Decision.Model], cfg.Providers[in.Route.Decision.Provider]
	buckets := map[[2]string]state.InferenceCharge{}
	add := func(bucket, metric string, amount, limit int64) {
		key := [2]string{bucket, metric}
		if previous, ok := buckets[key]; ok {
			limit = tighten(previous.Limit, limit)
		}
		buckets[key] = state.InferenceCharge{Bucket: bucket, Metric: metric, Amount: amount, Limit: limit}
	}
	now = now.UTC()
	maintainer := "maintainer:" + t.RepoID + ":" + t.AgentName
	issue := fmt.Sprintf("issue:%x", sha256.Sum256([]byte(t.CanonicalKey)))
	task := "task:" + t.TaskID
	est := int64(0)
	if cost != nil {
		est = *cost
	}
	for _, b := range budgetsFor(cfg, in.Route.Facts) {
		if b.TaskGPUSeconds != 0 || b.MaxGPUUtilizationPercent != 0 {
			return nil, core.MissingCapability("gpu_budget_unsupported", "the compatible adapter cannot enforce GPU resource limits")
		}
		add(task, "cost", est, tighten(b.TaskCostMicrosUSD, in.Installation.MaxCostMicrosUSD))
		add(issue, "cost", est, b.IssueCostMicrosUSD)
		add("pr:"+issue, "cost", est, b.PullRequestCostMicrosUSD)
		add(maintainer, "cost", est, b.MaintainerCostMicrosUSD)
		add("installation", "cost", est, b.InstallationCostMicrosUSD)
		add("day:"+now.Format("2006-01-02"), "cost", est, b.DailyCostMicrosUSD)
		add("month:"+now.Format("2006-01"), "cost", est, b.MonthlyCostMicrosUSD)
		add(task, "input-tokens", input, b.TaskInputTokens)
		add(task, "output-tokens", output, b.TaskOutputTokens)
		add(task, "seconds", seconds, tighten(b.TaskSeconds, tighten(int64(grant.MaxSeconds), int64(in.Effective.Limits.TaskSeconds))))
		add(task, "compute", model.EstimatedLocalComputeUnits, b.TaskLocalComputeUnits)
		if b.TaskLocalComputeUnits > 0 && model.EstimatedLocalComputeUnits == 0 {
			return nil, core.ResourceLimit("compute_units_unknown", "local compute units are required by policy")
		}
		add("installation", "slots", 1, b.MaxConcurrentInference)
	}
	add(maintainer, "slots", 1, int64(in.Effective.Limits.MaxParallel))
	add("provider:"+in.Route.Decision.Provider, "slots", 1, provider.MaxConcurrentInference)
	add("model:"+in.Route.Decision.Model, "slots", 1, model.MaxConcurrentInference)
	add(task, "attempts", 1, int64(in.Route.AttemptLimit))
	charges := make([]state.InferenceCharge, 0, len(buckets))
	for _, charge := range buckets {
		if charge.Metric == "cost" && cost == nil {
			if charge.Limit > 0 {
				return nil, core.ResourceLimit("inference_price_unknown", "a hard ceiling requires configured inference pricing")
			}
			continue
		}
		charges = append(charges, charge)
	}
	slices.SortFunc(charges, func(a, b state.InferenceCharge) int {
		return strings.Compare(a.Bucket+"|"+a.Metric, b.Bucket+"|"+b.Metric)
	})
	return charges, nil
}

// RoutingAttemptSummary is used by the CLI without exposing provider endpoints or credentials.
type RoutingAttemptSummary struct {
	state.InferenceAttempt
	Charges []state.InferenceCharge `json:"charges"`
}

func (s *Service) RoutingHistory(ctx context.Context, taskID string) ([]RoutingAttemptSummary, error) {
	attempts, err := s.store.InferenceAttempts(ctx, taskID)
	if err != nil {
		return nil, err
	}
	out := make([]RoutingAttemptSummary, 0, len(attempts))
	for _, attempt := range attempts {
		charges, err := s.store.InferenceCharges(ctx, attempt.RunID)
		if err != nil {
			return nil, err
		}
		out = append(out, RoutingAttemptSummary{attempt, charges})
	}
	return out, nil
}

type ModelStatus struct {
	Name             string   `json:"name"`
	Provider         string   `json:"provider"`
	Destination      string   `json:"destination"`
	Capabilities     []string `json:"capabilities"`
	ContextTokens    int64    `json:"contextTokens"`
	ApprovalRequired bool     `json:"approvalRequired"`
	State            string   `json:"state"`
	Health           string   `json:"health"`
	LastObservedAt   string   `json:"lastObservedAt,omitempty"`
}

type ModelRegistryStatus struct {
	Digest string        `json:"routingDigest,omitempty"`
	Models []ModelStatus `json:"models"`
}

func (s *Service) ModelRegistry(ctx context.Context) (ModelRegistryStatus, error) {
	inst, _, err := s.loadInstallation()
	out := ModelRegistryStatus{Models: []ModelStatus{}}
	if err != nil || inst.Routing == nil {
		return out, err
	}
	out.Digest = inst.Routing.Digest
	observed, err := s.store.ModelObservations(ctx, out.Digest)
	if err != nil {
		return out, err
	}
	for name, model := range inst.Routing.Models {
		p := inst.Routing.Providers[model.Provider]
		status := "configured"
		switch {
		case model.Enabled != nil && !*model.Enabled:
			status = "disabled"
		case p.Adapter != "openai-compatible" || model.EngineBinding != "":
			status = "binding-unqualified"
		}
		observation := observed[name]
		health := "unknown"
		if at, err := time.Parse(time.RFC3339Nano, observation.At); err == nil && s.clock.Now().Sub(at) < 5*time.Minute {
			switch observation.Outcome {
			case "unavailable", "provider-unavailable":
				health = "unavailable"
			case "blocked", "unknown":
				health = "degraded"
			default:
				health = "available"
			}
		}
		out.Models = append(out.Models, ModelStatus{name, model.Provider, p.Destination, model.Capabilities, model.ContextTokens, model.RequireApproval, status, health, observation.At})
	}
	slices.SortFunc(out.Models, func(a, b ModelStatus) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

type ModelProbeResult struct {
	Model                string          `json:"model"`
	State                string          `json:"state"`
	DurationMilliseconds int64           `json:"durationMilliseconds"`
	Usage                *core.UsageData `json:"usage"`
}

func (s *Service) TestModel(ctx context.Context, modelName, actor string) (ModelProbeResult, error) {
	if modelName == "" {
		return ModelProbeResult{}, core.InvalidInput("missing_model", "a model name is required")
	}
	inst, present, err := s.loadInstallation()
	if err != nil {
		return ModelProbeResult{}, err
	}
	if !present || inst.Routing == nil {
		return ModelProbeResult{}, core.MissingCapability("routing_unavailable", "model routing is not configured")
	}
	if actor == "" {
		actor = s.currentActor()
	}
	if len(inst.TrustedActors) > 0 && !slices.Contains(inst.TrustedActors, actor) {
		return ModelProbeResult{}, core.AuthDenied("untrusted_actor", "actor may not test inference endpoints")
	}
	cfg := inst.Routing
	decision, err := cfg.Choose(policy.RoutingFacts{DataClass: "repository", ContextTokens: 512, Capabilities: []string{"structured-output"}}, modelName, "", false)
	if err != nil {
		return ModelProbeResult{}, err
	}
	if decision.RequireApproval {
		return ModelProbeResult{}, core.AuthDenied("probe_model_restricted", "a restricted model requires task-bound approval")
	}
	m, p := cfg.Models[decision.Model], cfg.Providers[decision.Provider]
	const output = 64
	const seconds = 30
	input := m.ContextTokens - output
	if input < 512 {
		return ModelProbeResult{}, core.MissingCapability("probe_context_too_small", "model context is too small for the synthetic probe")
	}
	cost, err := priceBound(m.Pricing, input, output)
	if err != nil {
		return ModelProbeResult{}, err
	}
	secret, err := s.routingSecret(p.AuthRef)
	if err != nil {
		return ModelProbeResult{}, err
	}
	id := "probe_" + uuid.NewString()
	in := pipelineInput{Task: state.TaskRecord{TaskID: id, RepoID: "installation", AgentName: "probe", CanonicalKey: id},
		Installation: inst, Route: &routedRun{Decision: decision, AttemptLimit: 1}}
	charges, err := inferenceCharges(cfg, in, state.GrantRecord{}, input, output, seconds, cost, s.clock.Now())
	if err != nil {
		return ModelProbeResult{}, err
	}
	attempt := state.InferenceAttempt{RunID: id, TaskID: id, Profile: decision.Profile, Model: modelName, Provider: decision.Provider,
		Revision: m.Revision, PolicyDigest: cfg.Digest, Reason: "synthetic-probe", ApprovedBy: actor}
	if err := s.store.ReserveInferenceProbe(ctx, attempt, charges); err != nil {
		return ModelProbeResult{}, err
	}
	probeCtx, cancel := context.WithTimeout(ctx, seconds*time.Second)
	s.registerRunCancel(id, cancel)
	defer func() { s.unregisterRunCancel(id); cancel() }()
	start := time.Now()
	proposal, callErr := providers.Complete(probeCtx, p, m, secret, "Synthetic connectivity check. Return an empty file list and the summary ok.", output)
	actual := map[string]int64{"slots": 0, "seconds": max(1, int64(time.Since(start).Seconds()))}
	if proposal.Usage != nil {
		inTok, outTok := int64(proposal.Usage.InputTokens), int64(proposal.Usage.OutputTokens)
		actual["input-tokens"], actual["output-tokens"] = inTok, outTok
		used, err := priceBound(m.Pricing, inTok, outTok)
		if err != nil {
			callErr = err
		}
		if used != nil {
			actual["cost"] = *used
			proposal.Usage.CostMicrosUSD = used
		}
		if inTok > input || outTok > output {
			callErr = core.Blocked("inference_meter_violation", "probe exceeded its reserved envelope")
		}
	}
	outcome := "available"
	if core.ExitCodeOf(callErr) == core.ExitUncertain {
		outcome = "uncertain"
		delete(actual, "slots")
	} else if callErr != nil {
		outcome = "unavailable"
	}
	if err := s.store.SettleInference(context.WithoutCancel(ctx), id, outcome, actual); err != nil {
		return ModelProbeResult{}, err
	}
	if outcome == "uncertain" {
		callErr = core.Uncertain("inference_outcome_uncertain", "confirm provider completion before reconciling "+id+" "+id)
	}
	return ModelProbeResult{modelName, outcome, time.Since(start).Milliseconds(), proposal.Usage}, callErr
}

func (s *Service) RoutingPerformance(ctx context.Context, taskID string) ([]state.RoutingPerformance, error) {
	task, err := s.store.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	return s.store.RoutingPerformanceForRepo(ctx, task.RepoID)
}

func historicalChoice(candidates []string, reports []state.RoutingPerformance, digest, profile string, minSamples int64) string {
	if len(candidates) < 2 {
		return ""
	}
	qualified := map[string]state.RoutingPerformance{}
	for _, r := range reports {
		if r.PolicyDigest == digest && r.Profile == profile && r.Tasks >= minSamples && r.Verified > 0 && r.CostPerVerifiedTaskMicrosUSD != nil {
			qualified[r.EntryModel] = r
		}
	}
	baseline, ok := qualified[candidates[0]]
	if !ok {
		return ""
	}
	bestCost := *baseline.CostPerVerifiedTaskMicrosUSD
	choice := ""
	for _, name := range candidates[1:] {
		r, ok := qualified[name]
		if !ok || *r.CostPerVerifiedTaskMicrosUSD >= bestCost {
			continue
		}
		ratio := big.NewRat(r.Verified, r.Tasks)
		if ratio.Cmp(big.NewRat(baseline.Verified, baseline.Tasks)) < 0 {
			continue
		}
		choice, bestCost = name, *r.CostPerVerifiedTaskMicrosUSD
	}
	return choice
}

func (s *Service) ReconcileInference(ctx context.Context, taskID, runID, actor string) error {
	if taskID == "" || runID == "" {
		return core.InvalidInput("missing_inference_run", "both task and run IDs are required")
	}
	inst, present, err := s.loadInstallation()
	if err != nil {
		return err
	}
	if !present {
		return core.AuthDenied("installation_config_missing", "inference reconciliation requires installation authority")
	}
	if actor == "" {
		actor = s.currentActor()
	}
	if len(inst.TrustedActors) > 0 && !slices.Contains(inst.TrustedActors, actor) {
		return core.AuthDenied("untrusted_actor", "actor may not reconcile inference")
	}
	return s.store.ReconcileInference(ctx, taskID, runID, actor)
}
