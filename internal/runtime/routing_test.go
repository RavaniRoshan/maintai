package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/state"
)

func TestRoutedRepairEscalatesWithApprovalAfterRestart(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap unavailable")
	}
	ctx := context.Background()
	repo := initOrdersFixtureRepo(t)
	patch := ordersRoutingPatch(t, repo)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		n := calls.Add(1)
		if n == 1 {
			fmt.Fprint(w, `{"model":"economical","choices":[{"message":{"content":"invalid candidate"}}],"usage":{"prompt_tokens":15,"completion_tokens":10}}`)
			return
		}
		if n != 2 || request.Model != "advanced" {
			t.Errorf("unexpected model request %d %s", n, request.Model)
		}
		content, _ := json.Marshal(map[string]string{"patch": patch, "summary": "pagination fixed"})
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "advanced", "choices": []any{map[string]any{"message": map[string]string{"content": string(content)}}}, "usage": map[string]int{"prompt_tokens": 60, "completion_tokens": 40}})
	}))
	defer server.Close()
	home := t.TempDir()
	writeTestInstallationConfig(t, home, repoRoot(t), "fix-orders")
	config := fmt.Sprintf(`version: 1
providers:
  test:
    adapter: openai-compatible
    endpointURL: %s/v1
    destination: local
    dataClasses: [repository]
models:
  cheap: {provider: test, modelId: economical, capabilities: [structured-output], contextTokens: 32768}
  strong: {provider: test, modelId: advanced, capabilities: [structured-output], contextTokens: 32768}
profiles:
  start: [cheap]
  next: [strong]
routing:
  defaultProfile: start
  escalation:
    maxTotalAttempts: 2
    maxDepth: 1
    tiers:
      - {fromProfile: start, profile: next, afterAttempts: 1, 'on': [reasoning-failure], requireApproval: true}
privacy: {mode: local-only, allowedProviders: [test]}
`, server.URL)
	if err := os.WriteFile(filepath.Join(home, "model-routing.yaml"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	svc, err := NewService(ctx, home, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = svc.Close() }()
	plan, err := svc.Plan(ctx, repo)
	if err != nil || calls.Load() != 0 || plan.RoutingDigest == "" {
		t.Fatalf("plan=%+v calls=%d err=%v", plan, calls.Load(), err)
	}
	res, err := svc.Solve(ctx, SolveInput{RepoRoot: repo, Actor: "local:shiva", LocalText: "Fix exact page boundary"})
	if err == nil || calls.Load() != 1 || res.Task.TaskID == "" {
		t.Fatalf("waiting result=%+v calls=%d err=%v", res, calls.Load(), err)
	}
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
	svc, err = NewService(ctx, home, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err = svc.ResumeTask(ctx, ResumeInput{TaskID: res.Task.TaskID, Actor: "local:shiva", Model: "strong", ApproveModel: true})
	if err != nil || res.Evidence.Grade != "V3" || calls.Load() != 2 {
		t.Fatalf("resumed result=%+v calls=%d err=%v", res, calls.Load(), err)
	}
	attempts, err := svc.Store().InferenceAttempts(ctx, res.Task.TaskID)
	if err != nil || len(attempts) != 2 || attempts[1].ApprovedBy != "local:shiva" {
		t.Fatalf("attempts=%+v err=%v", attempts, err)
	}
}

func ordersRoutingPatch(t *testing.T, repo string) string {
	t.Helper()
	const fixture = "../../tests/testdata/adapters/fixture-agent.py"
	path, err := filepath.Abs(fixture)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("python3", path)
	cmd.Dir = repo
	cmd.Stdin = strings.NewReader(`{"taskId":"fixture","runId":"fixture"}`)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", output, err)
	}
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v", out, err)
		}
		return string(out)
	}
	git("add", ".")
	patch := git("diff", "--cached")
	git("reset", "--hard", "HEAD")
	return patch
}

func TestRoutingPlanRejectsChangedProviderPolicy(t *testing.T) {
	ctx := context.Background()
	home, repo := t.TempDir(), initOrdersFixtureRepo(t)
	writeTestInstallationConfig(t, home, repoRoot(t), "fix-orders")
	path := filepath.Join(home, "model-routing.yaml")
	config := `version: 1
providers:
  local: {adapter: openai-compatible, endpointURL: "http://127.0.0.1:8111/v1", destination: local, dataClasses: [repository]}
models:
  economical: {provider: local, modelId: local-model, capabilities: [structured-output], contextTokens: 32768}
profiles: {default: [economical]}
routing: {defaultProfile: default}
privacy: {mode: local-only, allowedProviders: [local]}
`
	if err := os.WriteFile(path, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	svc, err := NewService(ctx, home, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	plan, err := svc.Plan(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(config, "8111", "8222", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Apply(ctx, repo, plan.PlanID)
	var blocked *core.Error
	if !errors.As(err, &blocked) || blocked.Code != "stale_plan" {
		t.Fatalf("expected stale plan, got %v", err)
	}
}

func TestRouteDoesNotTreatMissingPrerequisiteAsVerificationFailure(t *testing.T) {
	ev := core.VerificationEvidence{
		SuiteIntact: true, BaseWitness: core.BaseInconclusive, CandidateWitness: core.CandidateInconclusive,
		Gaps: []string{"required check unavailable"},
	}
	if got := routeEvidenceOutcome(ev); got != "" {
		t.Fatalf("precondition failure classified as %q", got)
	}
}

func TestRoutedProviderOutageUsesOnlyApprovedFallback(t *testing.T) {
	ctx := context.Background()
	repo, home := initOrdersFixtureRepo(t), t.TempDir()
	writeTestInstallationConfig(t, home, repoRoot(t), "fix-orders")
	var outs, backs atomic.Int32
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		outs.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer down.Close()
	backup := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		backs.Add(1)
		fmt.Fprint(w, `{"model":"spare","choices":[{"message":{"content":"{\"patch\":\"\",\"summary\":\"no patch\"}"}}],"usage":{"prompt_tokens":12,"completion_tokens":4}}`)
	}))
	defer backup.Close()
	cfg := fmt.Sprintf(`version: 1
providers:
  primary: {adapter: openai-compatible, endpointURL: "%s/v1", destination: local, dataClasses: [repository]}
  backup: {adapter: openai-compatible, endpointURL: "%s/v1", destination: local, dataClasses: [repository]}
  forbidden: {adapter: openai-compatible, endpointURL: "https://unused.example/v1", destination: cloud, dataClasses: [repository]}
models:
  primary: {provider: primary, modelId: main, capabilities: [structured-output], contextTokens: 32768}
  cloud: {provider: forbidden, modelId: hosted, capabilities: [structured-output], contextTokens: 32768}
  backup: {provider: backup, modelId: spare, capabilities: [structured-output], contextTokens: 32768}
profiles: {default: [primary], fallback: [cloud, backup]}
routing:
  defaultProfile: default
  escalation:
    maxTotalAttempts: 2
    maxDepth: 1
    tiers:
      - {fromProfile: default, profile: fallback, afterAttempts: 1, 'on': [provider-unavailable]}
privacy: {mode: local-only, allowedProviders: [primary, backup, forbidden]}
`, down.URL, backup.URL)
	if err := os.WriteFile(filepath.Join(home, "model-routing.yaml"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	svc, err := NewService(ctx, home, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	res, err := svc.Solve(ctx, SolveInput{RepoRoot: repo, Actor: "local:shiva", LocalText: "Inspect pagination"})
	if err == nil || outs.Load() != 1 || backs.Load() != 1 || res.Task.TaskID == "" {
		t.Fatalf("outage=%d backup=%d result=%+v err=%v", outs.Load(), backs.Load(), res, err)
	}
	attempts, err := svc.Store().InferenceAttempts(ctx, res.Task.TaskID)
	if err != nil || len(attempts) != 2 || attempts[1].Provider != "backup" || attempts[0].Outcome != "provider-unavailable" {
		t.Fatalf("attempts=%+v err=%v", attempts, err)
	}
	decisions, err := svc.Store().RoutingDecisions(ctx, res.Task.TaskID)
	if err != nil || len(decisions) < 2 || !strings.Contains(decisions[1].PayloadJSON, `"cloud":"destination-denied"`) {
		t.Fatalf("decisions=%+v err=%v", decisions, err)
	}
}

func TestHistoricalRankingRequiresComparableVerifiedOutcomes(t *testing.T) {
	costly, cheap := int64(50), int64(10)
	stats := []state.RoutingPerformance{
		{PolicyDigest: "current", Profile: "work", EntryModel: "default", Tasks: 10, Verified: 8, CostPerVerifiedTaskMicrosUSD: &costly},
		{PolicyDigest: "current", Profile: "work", EntryModel: "economical", Tasks: 10, Verified: 6, CostPerVerifiedTaskMicrosUSD: &cheap},
		{PolicyDigest: "old", Profile: "work", EntryModel: "economical", Tasks: 10, Verified: 10, CostPerVerifiedTaskMicrosUSD: &cheap},
	}
	if got := historicalChoice([]string{"default", "economical"}, stats, "current", "work", 5); got != "" {
		t.Fatalf("ranker preferred mismatched or less reliable model %q", got)
	}
	stats[1].Verified = 8
	if got := historicalChoice([]string{"default", "economical"}, stats, "current", "work", 5); got != "economical" {
		t.Fatalf("expected economical qualified model, got %q", got)
	}
	if got := historicalChoice([]string{"default", "economical"}, stats, "current", "work", 11); got != "" {
		t.Fatalf("ranker changed a profile with insufficient samples: %q", got)
	}
}

func TestRoutedVerificationEscalationContinuesFromScopedCandidate(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap not available")
	}
	ctx := context.Background()
	repo, home := initOrdersFixtureRepo(t), t.TempDir()
	writeTestInstallationConfig(t, home, repoRoot(t), "fix-orders")
	full := ordersRoutingPatch(t, repo)
	index := strings.Index(full, "diff --git a/tests/")
	if index < 0 {
		t.Fatal("fixture is missing regression diff")
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Model    string `json:"model"`
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		patch := full[:index]
		if calls.Add(1) == 2 {
			patch = full[index:]
			if request.Model != "second" || len(request.Messages) < 2 || strings.Contains(request.Messages[1].Content, "end = total - 1") {
				t.Errorf("second attempt did not see the scoped prior candidate")
			}
		}
		proposal, _ := json.Marshal(map[string]string{"patch": patch, "summary": "candidate"})
		_ = json.NewEncoder(w).Encode(map[string]any{"model": request.Model,
			"choices": []any{map[string]any{"message": map[string]string{"content": string(proposal)}}},
			"usage":   map[string]int{"prompt_tokens": 50, "completion_tokens": 40}})
	}))
	defer server.Close()
	cfg := fmt.Sprintf(`version: 1
providers:
  local: {adapter: openai-compatible, endpointURL: "%s/v1", destination: local, dataClasses: [repository]}
models:
  first: {provider: local, modelId: first, capabilities: [structured-output], contextTokens: 32768}
  second: {provider: local, modelId: second, capabilities: [structured-output], contextTokens: 32768}
profiles: {default: [first], escalation: [second]}
routing:
  defaultProfile: default
  escalation:
    maxTotalAttempts: 2
    maxDepth: 1
    tiers:
      - {fromProfile: default, profile: escalation, afterAttempts: 1, 'on': [reproduction-inconclusive]}
privacy: {mode: local-only, allowedProviders: [local]}
`, server.URL)
	if err := os.WriteFile(filepath.Join(home, "model-routing.yaml"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	svc, err := NewService(ctx, home, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	result, err := svc.Solve(ctx, SolveInput{RepoRoot: repo, Actor: "local:shiva", LocalText: "Restore the final order on exact page boundaries"})
	if err != nil || result.Evidence.Grade != core.GradeV3 || calls.Load() != 2 {
		t.Fatalf("result=%+v calls=%d err=%v", result, calls.Load(), err)
	}
	report, err := svc.RoutingPerformance(ctx, result.Task.TaskID)
	if err != nil || len(report) != 1 || report[0].Verified != 1 || report[0].Attempts != 2 || report[0].CostPerVerifiedTaskMicrosUSD != nil {
		t.Fatalf("performance=%+v err=%v", report, err)
	}
}
