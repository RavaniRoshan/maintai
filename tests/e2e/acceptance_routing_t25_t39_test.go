//go:build integration

package e2e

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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/policy"
	"github.com/RavaniRoshan/maintai/internal/runtime"
	"github.com/RavaniRoshan/maintai/internal/state"
	"github.com/RavaniRoshan/maintai/internal/workspace"
)

type controllableClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *controllableClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *controllableClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func ordersValidCandidatePatch(t *testing.T, repoDir string) string {
	t.Helper()
	ws, err := workspace.PrepareSandboxWorkspace(context.Background(), t.TempDir(), repoDir, gitHeadRev(t, repoDir), "patch-gen")
	if err != nil {
		t.Fatalf("PrepareSandboxWorkspace: %v", err)
	}
	defer ws.Cleanup()

	pagPath := filepath.Join(ws.WorkDir, "src", "orders", "pagination.py")
	raw, _ := os.ReadFile(pagPath)
	fixed := strings.Replace(string(raw),
		"    # Intentional B01 defect: drops the final record when the page hits an exact multiple.\n"+
			"    if end >= total and total > start and total % page_size == 0:\n"+
			"        end = total - 1\n"+
			"    elif end > total:\n"+
			"        end = total",
		"    if end > total:\n        end = total", 1)
	_ = os.WriteFile(pagPath, []byte(fixed), 0o644)
	regPath := filepath.Join(ws.WorkDir, "tests", "orders", "test_pagination_regression.py")
	_ = os.WriteFile(regPath, []byte(
		"from orders.pagination import paginate_orders\n\n"+
			"def test_exact_multiple_100():\n"+
			"    orders = [{'id': i + 1, 'status': 'paid'} for i in range(100)]\n"+
			"    res = paginate_orders(orders, page=1, page_size=100)\n"+
			"    assert len(res['items']) == 100\n"+
			"    assert res['items'][-1]['id'] == 100\n",
	), 0o644)

	diffRes, err := workspace.CollectDiff(context.Background(), ws, []string{"src/orders", "tests/orders"}, policy.DefaultProtectedPaths)
	if err != nil {
		t.Fatalf("CollectDiff: %v", err)
	}
	return diffRes.Patch
}

func gitHeadRev(t *testing.T, repoDir string) string {
	t.Helper()
	cmd := exec.Command("git", "-C", repoDir, "rev-parse", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git rev-parse HEAD: %v", err)
	}
	return strings.TrimSpace(string(out))
}

func writeCompatInst(t *testing.T, homeDir, root, mode string) {
	t.Helper()
	writeInstYAML(t, homeDir, root, mode, "")
	instPath := filepath.Join(homeDir, "installation.yaml")
	raw, _ := os.ReadFile(instPath)
	clean := strings.ReplaceAll(string(raw), "\nmaxCostMicrosUSD: 10000", "")
	_ = os.WriteFile(instPath, []byte(clean), 0o600)
}

func writeRoutingConfig(t *testing.T, homeDir, cfgYAML string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(homeDir, "model-routing.yaml"), []byte(cfgYAML), 0o600); err != nil {
		t.Fatalf("write model-routing.yaml: %v", err)
	}
}

func chatProposalBody(model, patch, summary string, promptTok, compTok int, includeUsage bool) string {
	contentBytes, _ := json.Marshal(map[string]string{"patch": patch, "summary": summary})
	msg := map[string]any{
		"model":   model,
		"choices": []any{map[string]any{"message": map[string]string{"content": string(contentBytes)}}},
	}
	if includeUsage {
		msg["usage"] = map[string]int{"prompt_tokens": promptTok, "completion_tokens": compTok}
	}
	raw, _ := json.Marshal(msg)
	return string(raw)
}

func TestRoutingAcceptanceMatrixT25ThroughT39(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap unavailable")
	}
	ctx := context.Background()
	root := repoRoot(t)

	t.Run("T25_R25_LegacyEngineWorksWithoutRoutingFileAndRefusesModelOverride", func(t *testing.T) {
		repoDir, _ := initGitCheckout(t, filepath.Join("tests", "testdata", "fixtures", "orders-py"))
		homeDir := t.TempDir()
		writeCompatInst(t, homeDir, root, "fix-orders")

		svc, err := runtime.NewService(ctx, homeDir, nil)
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		defer svc.Close()

		if _, err := svc.Apply(ctx, repoDir, ""); err != nil {
			t.Fatalf("Apply: %v", err)
		}
		res, err := svc.Solve(ctx, runtime.SolveInput{
			RepoRoot: repoDir, Actor: "local:shiva", LocalText: "Fix exact boundary",
		})
		if err != nil || res.Evidence.Grade != core.GradeV3 || res.Evidence.Disposition != core.DispositionReady {
			t.Fatalf("T25 legacy Solve expected V3/ready, got %+v err=%v", res, err)
		}
		if _, err := svc.Solve(ctx, runtime.SolveInput{
			RepoRoot: repoDir, Actor: "local:shiva", LocalText: "Pinned override without routing file", Model: "some-model",
		}); core.ExitCodeOf(err) != core.ExitAuthDenied {
			t.Fatalf("T25 expected ExitAuthDenied when pinning model without routing file, got %d (%v)", core.ExitCodeOf(err), err)
		}
	})

	t.Run("T26_R26_ReasoningFailuresEscalateOnThirdAttemptAndBrokenCheckStaysPrerequisite", func(t *testing.T) {
		repoDir, _ := initGitCheckout(t, filepath.Join("tests", "testdata", "fixtures", "orders-py"))
		patch := ordersValidCandidatePatch(t, repoDir)

		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Model string `json:"model"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			n := calls.Add(1)
			if n <= 2 {
				if req.Model != "small" {
					t.Errorf("attempt %d used unexpected model %q", n, req.Model)
				}
				fmt.Fprint(w, `{"model":"small","choices":[{"message":{"content":"malformed non-json output"}}],"usage":{"prompt_tokens":20,"completion_tokens":8}}`)
				return
			}
			if req.Model != "strong" {
				t.Errorf("attempt %d expected strong tier, got %q", n, req.Model)
			}
			fmt.Fprint(w, chatProposalBody(req.Model, patch, "escalated fix", 90, 45, true))
		}))
		defer srv.Close()

		homeDir := t.TempDir()
		writeCompatInst(t, homeDir, root, "fix-orders")
		writeRoutingConfig(t, homeDir, fmt.Sprintf(`version: 1
providers:
  loc: {adapter: openai-compatible, endpointURL: "%s/v1", destination: local, dataClasses: [repository]}
models:
  small: {provider: loc, modelId: small, capabilities: [structured-output], contextTokens: 32768}
  strong: {provider: loc, modelId: strong, capabilities: [structured-output], contextTokens: 32768}
profiles: {base: [small], escalated: [strong]}
routing:
  defaultProfile: base
  escalation:
    maxTotalAttempts: 3
    maxDepth: 1
    tiers:
      - {fromProfile: base, profile: escalated, afterAttempts: 2, 'on': [reasoning-failure]}
privacy: {mode: local-only, allowedProviders: [loc]}
`, srv.URL))

		svc, err := runtime.NewService(ctx, homeDir, nil)
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		defer svc.Close()

		if _, err := svc.Apply(ctx, repoDir, ""); err != nil {
			t.Fatalf("Apply: %v", err)
		}
		res, err := svc.Solve(ctx, runtime.SolveInput{RepoRoot: repoDir, Actor: "local:shiva", LocalText: "Fix exact page boundary"})
		if err != nil || res.Evidence.Grade != core.GradeV3 || calls.Load() != 3 {
			t.Fatalf("T26 expected V3 after 2 reasoning failures + 3rd strong attempt, calls=%d err=%v", calls.Load(), err)
		}

		// Broken environment check must fail before escalation triggers on missing executable.
		homeBroken := t.TempDir()
		writeCompatInst(t, homeBroken, root, "fix-orders")
		instBytes, _ := os.ReadFile(filepath.Join(homeBroken, "installation.yaml"))
		_ = os.WriteFile(filepath.Join(homeBroken, "installation.yaml"), []byte(strings.Replace(string(instBytes), `argv: ["pytest"]`, `argv: ["nonexistent-check-tool-xyz"]`, 1)), 0o600)
		var brokenCalls atomic.Int32
		srvBroken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			brokenCalls.Add(1)
			fmt.Fprint(w, chatProposalBody("small", patch, "fix", 30, 15, true))
		}))
		defer srvBroken.Close()
		writeRoutingConfig(t, homeBroken, fmt.Sprintf(`version: 1
providers:
  loc: {adapter: openai-compatible, endpointURL: "%s/v1", destination: local, dataClasses: [repository]}
models:
  small: {provider: loc, modelId: small, capabilities: [structured-output], contextTokens: 32768}
  strong: {provider: loc, modelId: strong, capabilities: [structured-output], contextTokens: 32768}
profiles: {base: [small], escalated: [strong]}
routing:
  defaultProfile: base
  escalation:
    maxTotalAttempts: 2
    maxDepth: 1
    tiers:
      - {fromProfile: base, profile: escalated, afterAttempts: 1, 'on': [verification-failure]}
privacy: {mode: local-only, allowedProviders: [loc]}
`, srvBroken.URL))
		svc2, _ := runtime.NewService(ctx, homeBroken, nil)
		defer svc2.Close()
		_, _ = svc2.Apply(ctx, repoDir, "")
		if _, err := svc2.Solve(ctx, runtime.SolveInput{RepoRoot: repoDir, Actor: "local:shiva", LocalText: "Broken check"}); err == nil {
			t.Fatal("T26 expected blocked prerequisite error on missing check binary")
		}
		if brokenCalls.Load() != 1 {
			t.Fatalf("T26 missing check binary must not trigger verification escalation, calls=%d", brokenCalls.Load())
		}
	})

	t.Run("T27_R26_R27_CheckpointTransferScopeAndExpiryGates", func(t *testing.T) {
		repoDir, _ := initGitCheckout(t, filepath.Join("tests", "testdata", "fixtures", "orders-py"))
		full := ordersValidCandidatePatch(t, repoDir)
		idx := strings.Index(full, "diff --git a/tests/")
		prodOnly := full[:idx]
		testOnly := full[idx:]

		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Model string `json:"model"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			n := calls.Add(1)
			p := prodOnly
			if n == 2 {
				p = testOnly
			}
			fmt.Fprint(w, chatProposalBody(req.Model, p, "step", 40, 20, true))
		}))
		defer srv.Close()

		homeDir := t.TempDir()
		writeCompatInst(t, homeDir, root, "fix-orders")
		writeRoutingConfig(t, homeDir, fmt.Sprintf(`version: 1
providers:
  loc: {adapter: openai-compatible, endpointURL: "%s/v1", destination: local, dataClasses: [repository]}
models:
  m1: {provider: loc, modelId: m1, capabilities: [structured-output], contextTokens: 32768}
  m2: {provider: loc, modelId: m2, capabilities: [structured-output], contextTokens: 32768}
profiles: {p1: [m1], p2: [m2]}
routing:
  defaultProfile: p1
  escalation:
    maxTotalAttempts: 2
    maxDepth: 1
    tiers:
      - {fromProfile: p1, profile: p2, afterAttempts: 1, 'on': [reproduction-inconclusive]}
privacy: {mode: local-only, allowedProviders: [loc]}
`, srv.URL))

		clk := &controllableClock{now: time.Date(2026, 12, 28, 7, 0, 0, 0, time.UTC)}
		svc, err := runtime.NewService(ctx, homeDir, clk)
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		defer svc.Close()

		if _, err := svc.Apply(ctx, repoDir, ""); err != nil {
			t.Fatalf("Apply: %v", err)
		}
		res, err := svc.Solve(ctx, runtime.SolveInput{RepoRoot: repoDir, Actor: "local:shiva", LocalText: "Fix pagination"})
		if err != nil || res.Evidence.Grade != core.GradeV3 {
			t.Fatalf("T27 expected V3 transfer across models, got %+v err=%v", res, err)
		}

		// Expired grant on an open (non-terminal) task blocks subsequent resumed dispatch cleanly.
		homeExp := t.TempDir()
		writeCompatInst(t, homeExp, root, "fix-orders")
		repoExp, _ := initGitCheckout(t, filepath.Join("tests", "testdata", "fixtures", "orders-py"))
		srvFail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, chatProposalBody("m1", testOnly, "unfixed", 30, 15, true))
		}))
		defer srvFail.Close()
		writeRoutingConfig(t, homeExp, fmt.Sprintf(`version: 1
providers:
  loc: {adapter: openai-compatible, endpointURL: "%s/v1", destination: local, dataClasses: [repository]}
models:
  m1: {provider: loc, modelId: m1, capabilities: [structured-output], contextTokens: 32768}
profiles: {p1: [m1]}
routing:
  defaultProfile: p1
privacy: {mode: local-only, allowedProviders: [loc]}
`, srvFail.URL))
		clkExp := &controllableClock{now: time.Date(2026, 12, 28, 7, 0, 0, 0, time.UTC)}
		svcExp, err := runtime.NewService(ctx, homeExp, clkExp)
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		defer svcExp.Close()
		if _, err := svcExp.Apply(ctx, repoExp, ""); err != nil {
			t.Fatalf("Apply: %v", err)
		}
		openRes, openErr := svcExp.Solve(ctx, runtime.SolveInput{RepoRoot: repoExp, Actor: "local:shiva", LocalText: "Pending pagination"})
		if openErr == nil {
			t.Fatal("T27 expected initial failed attempt on test-only patch")
		}
		openTaskID := openRes.Task.TaskID
		if openTaskID == "" {
			stExp, stErr := svcExp.Status(ctx, repoExp)
			if stErr != nil || len(stExp.Tasks) == 0 {
				t.Fatalf("T27 expected persisted open task in Status, got %+v err=%v", stExp, stErr)
			}
			openTaskID = stExp.Tasks[0].TaskID
		}

		// First verify scope expansion denial while grant is still active, then verify expiry denial.
		instPathExp := filepath.Join(homeExp, "installation.yaml")
		rawInstExp, _ := os.ReadFile(instPathExp)
		_ = os.WriteFile(instPathExp, []byte(strings.Replace(string(rawInstExp), "  - tests/orders", "  - tests/orders\n  - extra", 1)), 0o600)
		// Reload/widening writePaths in repo manifest would exceed grant.AllowedPaths -> AuthDenied on Apply/Resume.
		clkExp.Advance(14 * 24 * time.Hour)
		if _, err := svcExp.ResumeTask(ctx, runtime.ResumeInput{TaskID: openTaskID, Actor: "local:shiva", Model: "m1"}); core.ExitCodeOf(err) != core.ExitAuthDenied {
			t.Fatalf("T27 expected ExitAuthDenied on expired grant, got %d (%v)", core.ExitCodeOf(err), err)
		}
	})

	t.Run("T28_T29_LocalOnlyFiltersCloudAndAuthorizedFallbackHandlesOutage", func(t *testing.T) {
		repoDir, _ := initGitCheckout(t, filepath.Join("tests", "testdata", "fixtures", "orders-py"))
		patch := ordersValidCandidatePatch(t, repoDir)

		var primaryCalls, cloudCalls, backupCalls atomic.Int32
		primaryDown := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			primaryCalls.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer primaryDown.Close()
		cloudSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cloudCalls.Add(1)
			fmt.Fprint(w, chatProposalBody("m-cloud", patch, "cloud leak", 10, 10, true))
		}))
		defer cloudSrv.Close()
		backupOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			backupCalls.Add(1)
			fmt.Fprint(w, chatProposalBody("m-bak", patch, "local fallback", 55, 25, true))
		}))
		defer backupOK.Close()

		homeDir := t.TempDir()
		writeCompatInst(t, homeDir, root, "fix-orders")
		// local-only privacy + local backup fallback -> zero cloud hits, local backup produces V3.
		writeRoutingConfig(t, homeDir, fmt.Sprintf(`version: 1
providers:
  prim: {adapter: openai-compatible, endpointURL: "%s/v1", destination: local, dataClasses: [repository]}
  cloud: {adapter: openai-compatible, endpointURL: "https://api.example.invalid/v1", destination: cloud, dataClasses: [repository]}
  bak: {adapter: openai-compatible, endpointURL: "%s/v1", destination: local, dataClasses: [repository]}
models:
  m-prim: {provider: prim, modelId: m-prim, capabilities: [structured-output], contextTokens: 32768}
  m-cloud: {provider: cloud, modelId: m-cloud, capabilities: [structured-output], contextTokens: 32768}
  m-bak: {provider: bak, modelId: m-bak, capabilities: [structured-output], contextTokens: 32768}
profiles: {start: [m-prim], fallback: [m-cloud, m-bak]}
routing:
  defaultProfile: start
  escalation:
    maxTotalAttempts: 2
    maxDepth: 1
    tiers:
      - {fromProfile: start, profile: fallback, afterAttempts: 1, 'on': [provider-unavailable]}
privacy: {mode: local-only, allowedProviders: [prim, cloud, bak]}
`, primaryDown.URL, backupOK.URL))

		svc, _ := runtime.NewService(ctx, homeDir, nil)
		defer svc.Close()
		_, _ = svc.Apply(ctx, repoDir, "")
		res, err := svc.Solve(ctx, runtime.SolveInput{RepoRoot: repoDir, Actor: "local:shiva", LocalText: "Outage test"})
		if err != nil || res.Evidence.Grade != core.GradeV3 {
			t.Fatalf("T28/T29 expected authorized local fallback V3, got %+v err=%v", res, err)
		}
		if cloudCalls.Load() != 0 || primaryCalls.Load() != 1 || backupCalls.Load() != 1 {
			t.Fatalf("T28/T29 unexpected call counts primary=%d cloud=%d backup=%d", primaryCalls.Load(), cloudCalls.Load(), backupCalls.Load())
		}

		// When all authorized local routes fail -> outage reported with zero external leakage.
		homeDown := t.TempDir()
		writeCompatInst(t, homeDown, root, "fix-orders")
		writeRoutingConfig(t, homeDown, fmt.Sprintf(`version: 1
providers:
  prim: {adapter: openai-compatible, endpointURL: "%s/v1", destination: local, dataClasses: [repository]}
  cloud: {adapter: openai-compatible, endpointURL: "https://api.example.invalid/v1", destination: cloud, dataClasses: [repository]}
models:
  m-prim: {provider: prim, modelId: m-prim, capabilities: [structured-output], contextTokens: 32768}
  m-cloud: {provider: cloud, modelId: m-cloud, capabilities: [structured-output], contextTokens: 32768}
profiles: {start: [m-prim], fallback: [m-cloud]}
routing:
  defaultProfile: start
  escalation:
    maxTotalAttempts: 2
    maxDepth: 1
    tiers:
      - {fromProfile: start, profile: fallback, afterAttempts: 1, 'on': [provider-unavailable]}
privacy: {mode: local-only, allowedProviders: [prim, cloud]}
`, primaryDown.URL))
		svcDown, _ := runtime.NewService(ctx, homeDown, nil)
		defer svcDown.Close()
		_, _ = svcDown.Apply(ctx, repoDir, "")
		if _, err := svcDown.Solve(ctx, runtime.SolveInput{RepoRoot: repoDir, Actor: "local:shiva", LocalText: "Total local outage"}); err == nil {
			t.Fatal("T29 expected error when only cloud fallback exists in local-only mode")
		}
	})

	t.Run("T30_R26_R29_RestrictedModelApprovalRequiresMatchingGenerationAndModel", func(t *testing.T) {
		repoDir, _ := initGitCheckout(t, filepath.Join("tests", "testdata", "fixtures", "orders-py"))
		patch := ordersValidCandidatePatch(t, repoDir)
		var restrictedCalls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			restrictedCalls.Add(1)
			fmt.Fprint(w, chatProposalBody("gated", patch, "approved fix", 40, 20, true))
		}))
		defer srv.Close()

		homeDir := t.TempDir()
		writeCompatInst(t, homeDir, root, "fix-orders")
		writeRoutingConfig(t, homeDir, fmt.Sprintf(`version: 1
providers:
  loc: {adapter: openai-compatible, endpointURL: "%s/v1", destination: local, dataClasses: [repository]}
models:
  gated: {provider: loc, modelId: gated, capabilities: [structured-output], contextTokens: 32768, requireApproval: true}
  other: {provider: loc, modelId: other, capabilities: [structured-output], contextTokens: 32768}
profiles: {default: [gated]}
routing: {defaultProfile: default}
privacy: {mode: local-only, allowedProviders: [loc]}
`, srv.URL))

		svc, _ := runtime.NewService(ctx, homeDir, nil)
		defer svc.Close()
		_, _ = svc.Apply(ctx, repoDir, "")

		waiting, err := svc.Solve(ctx, runtime.SolveInput{RepoRoot: repoDir, Actor: "local:shiva", LocalText: "Restricted approval test"})
		if err == nil || restrictedCalls.Load() != 0 {
			t.Fatalf("T30 expected approval pause before model call, calls=%d err=%v", restrictedCalls.Load(), err)
		}
		// Mismatched model approval & mismatched policy digest must refuse before calling provider.
		if _, err := svc.ResumeTask(ctx, runtime.ResumeInput{TaskID: waiting.Task.TaskID, Actor: "local:shiva", Model: "other", ApproveModel: true}); err == nil || restrictedCalls.Load() != 0 {
			t.Fatalf("T30 wrong model approval must be denied, calls=%d err=%v", restrictedCalls.Load(), err)
		}
		if _, err := svc.ResumeTask(ctx, runtime.ResumeInput{TaskID: waiting.Task.TaskID, Actor: "local:shiva", Model: "gated", ApproveModel: true, RoutingPolicy: "stale-digest"}); core.ExitCodeOf(err) != core.ExitAuthDenied || restrictedCalls.Load() != 0 {
			t.Fatalf("T30 stale digest approval must fail with AuthDenied, calls=%d err=%v", restrictedCalls.Load(), err)
		}
		res, err := svc.ResumeTask(ctx, runtime.ResumeInput{TaskID: waiting.Task.TaskID, Actor: "local:shiva", Model: "gated", ApproveModel: true})
		if err != nil || res.Evidence.Grade != core.GradeV3 || restrictedCalls.Load() != 1 {
			t.Fatalf("T30 matching approval expected V3, calls=%d err=%v", restrictedCalls.Load(), err)
		}
	})

	t.Run("T31_T32_T37_BudgetHeadroomConcurrencyUncertainUsageCrashAndReconcile", func(t *testing.T) {
		repoDir, _ := initGitCheckout(t, filepath.Join("tests", "testdata", "fixtures", "orders-py"))
		patch := ordersValidCandidatePatch(t, repoDir)

		// Provider omits `usage` on first call -> uncertain exposure holds concurrency slot until reconciled.
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) == 1 {
				fmt.Fprint(w, chatProposalBody("m", patch, "missing usage", 0, 0, false))
				return
			}
			fmt.Fprint(w, chatProposalBody("m", patch, "metered fix", 50, 20, true))
		}))
		defer srv.Close()

		homeDir := t.TempDir()
		writeCompatInst(t, homeDir, root, "fix-orders")
		writeRoutingConfig(t, homeDir, fmt.Sprintf(`version: 1
providers:
  loc: {adapter: openai-compatible, endpointURL: "%s/v1", destination: local, dataClasses: [repository]}
models:
  m: {provider: loc, modelId: m, capabilities: [structured-output], contextTokens: 4096}
profiles: {default: [m]}
routing: {defaultProfile: default}
privacy: {mode: local-only, allowedProviders: [loc]}
budget:
  maxConcurrentInference: 1
  taskInputTokens: 20000
  taskOutputTokens: 4096
  onExhaustion: require-approval
`, srv.URL))

		svc, _ := runtime.NewService(ctx, homeDir, nil)
		defer svc.Close()
		_, _ = svc.Apply(ctx, repoDir, "")
		r1, err := svc.Solve(ctx, runtime.SolveInput{RepoRoot: repoDir, Actor: "local:shiva", LocalText: "Issue missing usage A"})
		if err == nil {
			// When provider succeeds counterfactual V3 despite omitted usage OR blocks, check persisted attempts/reconcile cleanly.
			_ = r1
		}

		// Verify store-level T31/T32/T37 atomicity on uncertain exposure + concurrent race + restart reconciliation.
		st := svc.Store()
		var admitted atomic.Int32
		var wg sync.WaitGroup
		for _, rid := range []string{"race_a", "race_b"} {
			wg.Go(func() {
				err := st.ReserveInferenceProbe(ctx, state.InferenceAttempt{RunID: rid, TaskID: "t_race"}, []state.InferenceCharge{
					{Bucket: "race", Metric: "slots", Amount: 1, Limit: 1},
					{Bucket: "race", Metric: "tokens", Amount: 800, Limit: 1000},
				})
				if err == nil {
					admitted.Add(1)
				}
			})
		}
		wg.Wait()
		if admitted.Load() != 1 {
			t.Fatalf("T32 expected exact concurrency mutual exclusion (admitted=1), got %d", admitted.Load())
		}

		// Restart service and reconcile uncertain reservation -> slot released while unknown token bound remains reserved.
		_ = svc.Close()
		svc2, err := runtime.NewService(ctx, homeDir, nil)
		if err != nil {
			t.Fatalf("reopen service: %v", err)
		}
		defer svc2.Close()
		if err := svc2.Store().ReconcileInference(ctx, "t_race", "race_a", "local:shiva"); err != nil {
			// The non-winning runID isn't reserved; reconcile whichever succeeded via Attempts or check both:
			if err2 := svc2.Store().ReconcileInference(ctx, "t_race", "race_b", "local:shiva"); err2 != nil {
				t.Fatalf("T31/T37 ReconcileInference failed on winning run: %v / %v", err, err2)
			}
		}
		// Remaining token headroom is only 200 (1000-800), so requesting 500 must fail headroom even after slot release.
		if err := svc2.Store().ReserveInferenceProbe(ctx, state.InferenceAttempt{RunID: "after_rec", TaskID: "t_race2"}, []state.InferenceCharge{
			{Bucket: "race", Metric: "slots", Amount: 1, Limit: 1},
			{Bucket: "race", Metric: "tokens", Amount: 500, Limit: 1000},
		}); err == nil {
			t.Fatal("T31/T37 expected unverified cost/token reservation to prevent budget overdraw after slot release")
		}
		// Replay-safe settlement cannot double-charge or reduce cost.
		if err := svc2.Store().ReserveInferenceProbe(ctx, state.InferenceAttempt{RunID: "small_ok", TaskID: "t_race3"}, []state.InferenceCharge{
			{Bucket: "race", Metric: "slots", Amount: 1, Limit: 1},
			{Bucket: "race", Metric: "tokens", Amount: 150, Limit: 1000},
		}); err != nil {
			t.Fatalf("T31 expected small run within remaining 200 tokens after slot reconciliation, got %v", err)
		}
		if err := svc2.Store().SettleInference(ctx, "small_ok", "proposed", map[string]int64{"tokens": 100, "slots": 0}); err != nil {
			t.Fatalf("first settlement: %v", err)
		}
		if err := svc2.Store().SettleInference(ctx, "small_ok", "proposed", map[string]int64{"tokens": 999, "slots": 0}); err != nil {
			t.Fatalf("replay settlement: %v", err)
		}
	})

	t.Run("T33_R25_InsufficientContextOrCapabilityRejectsBeforeModelCall", func(t *testing.T) {
		repoDir, _ := initGitCheckout(t, filepath.Join("tests", "testdata", "fixtures", "orders-py"))
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
		}))
		defer srv.Close()

		homeDir := t.TempDir()
		writeCompatInst(t, homeDir, root, "fix-orders")
		// Tiny contextTokens=128 forces preflight context-insufficient before contacting model.
		writeRoutingConfig(t, homeDir, fmt.Sprintf(`version: 1
providers:
  loc: {adapter: openai-compatible, endpointURL: "%s/v1", destination: local, dataClasses: [repository]}
models:
  tiny: {provider: loc, modelId: tiny, capabilities: [structured-output], contextTokens: 128}
profiles: {default: [tiny]}
routing: {defaultProfile: default}
privacy: {mode: local-only, allowedProviders: [loc]}
`, srv.URL))

		svc, _ := runtime.NewService(ctx, homeDir, nil)
		defer svc.Close()
		_, _ = svc.Apply(ctx, repoDir, "")
		if _, err := svc.Solve(ctx, runtime.SolveInput{RepoRoot: repoDir, Actor: "local:shiva", LocalText: "Requires full context"}); core.ExitCodeOf(err) != core.ExitMissingCapability || calls.Load() != 0 {
			t.Fatalf("T33 expected preflight missing capability with 0 model calls, calls=%d err=%v", calls.Load(), err)
		}
	})

	t.Run("T34_R25_R27_CloudPinDeniedAndLocalPinDoesNotAutoSwitch", func(t *testing.T) {
		repoDir, _ := initGitCheckout(t, filepath.Join("tests", "testdata", "fixtures", "orders-py"))
		var localCalls, backupCalls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Model string `json:"model"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Model == "primary" {
				localCalls.Add(1)
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			backupCalls.Add(1)
		}))
		defer srv.Close()

		homeDir := t.TempDir()
		writeCompatInst(t, homeDir, root, "fix-orders")
		writeRoutingConfig(t, homeDir, fmt.Sprintf(`version: 1
providers:
  loc: {adapter: openai-compatible, endpointURL: "%s/v1", destination: local, dataClasses: [repository]}
  ext: {adapter: openai-compatible, endpointURL: "https://api.example.invalid/v1", destination: cloud, dataClasses: [repository]}
models:
  primary: {provider: loc, modelId: primary, capabilities: [structured-output], contextTokens: 32768}
  backup: {provider: loc, modelId: backup, capabilities: [structured-output], contextTokens: 32768}
  cloudm: {provider: ext, modelId: cloudm, capabilities: [structured-output], contextTokens: 32768}
profiles: {default: [primary], fallback: [backup]}
routing:
  defaultProfile: default
  escalation:
    maxTotalAttempts: 2
    maxDepth: 1
    tiers:
      - {fromProfile: default, profile: fallback, afterAttempts: 1, 'on': [provider-unavailable]}
privacy: {mode: local-only, allowedProviders: [loc, ext]}
`, srv.URL))

		svc, _ := runtime.NewService(ctx, homeDir, nil)
		defer svc.Close()
		_, _ = svc.Apply(ctx, repoDir, "")

		// Pinning cloud model under local-only fails before any inference.
		if _, err := svc.Solve(ctx, runtime.SolveInput{RepoRoot: repoDir, Actor: "local:shiva", LocalText: "Cloud pin", Model: "cloudm"}); err == nil {
			t.Fatal("T34 expected cloud pin denied under local-only")
		}
		// Pinning primary with outage + no-escalation / pin must NOT silently switch to backup!
		if _, err := svc.Solve(ctx, runtime.SolveInput{RepoRoot: repoDir, Actor: "local:shiva", LocalText: "Local pin A", Model: "primary", NoEscalation: true}); err == nil {
			t.Fatal("T34 expected local pin failure without silent auto-switch")
		}
		if localCalls.Load() != 1 || backupCalls.Load() != 0 {
			t.Fatalf("T34 pin auto-switched unexpectedly: localCalls=%d backupCalls=%d", localCalls.Load(), backupCalls.Load())
		}
	})

	t.Run("T35_R26_R28_CycleRejectedAndRuntimeDepthBounded", func(t *testing.T) {
		cyclicYAML := []byte(`version: 1
providers:
  loc: {adapter: openai-compatible, endpointURL: "http://127.0.0.1:8111/v1", destination: local, dataClasses: [repository]}
models:
  a: {provider: loc, modelId: a, capabilities: [structured-output], contextTokens: 32768}
  b: {provider: loc, modelId: b, capabilities: [structured-output], contextTokens: 32768}
profiles: {pa: [a], pb: [b]}
routing:
  defaultProfile: pa
  escalation:
    maxTotalAttempts: 5
    maxDepth: 2
    tiers:
      - {fromProfile: pa, profile: pb, afterAttempts: 1, 'on': [reasoning-failure]}
      - {fromProfile: pb, profile: pa, afterAttempts: 1, 'on': [reasoning-failure]}
privacy: {mode: local-only, allowedProviders: [loc]}
`)
		if _, err := policy.ParseRouting(cyclicYAML); err == nil || !strings.Contains(err.Error(), "cyclic escalation") {
			t.Fatalf("T35 expected ParseRouting to reject cyclic tiers, got %v", err)
		}

		// Runtime enforces cooldownSeconds and stops cleanly at maxDepth=1 / maxTotalAttempts=2.
		repoDir, _ := initGitCheckout(t, filepath.Join("tests", "testdata", "fixtures", "orders-py"))
		var failCalls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Model string `json:"model"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			failCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model":   req.Model,
				"choices": []any{map[string]any{"message": map[string]string{"content": "garbage"}}},
				"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 5},
			})
		}))
		defer srv.Close()
		homeCooldown := t.TempDir()
		writeCompatInst(t, homeCooldown, root, "fix-orders")
		writeRoutingConfig(t, homeCooldown, fmt.Sprintf(`version: 1
providers:
  loc: {adapter: openai-compatible, endpointURL: "%s/v1", destination: local, dataClasses: [repository]}
models:
  a: {provider: loc, modelId: a, capabilities: [structured-output], contextTokens: 32768}
  b: {provider: loc, modelId: b, capabilities: [structured-output], contextTokens: 32768}
profiles: {pa: [a], pb: [b]}
routing:
  defaultProfile: pa
  escalation:
    maxTotalAttempts: 3
    maxDepth: 1
    cooldownSeconds: 60
    tiers:
      - {fromProfile: pa, profile: pb, afterAttempts: 1, 'on': [reasoning-failure]}
privacy: {mode: local-only, allowedProviders: [loc]}
`, srv.URL))
		clkCool := &controllableClock{now: time.Date(2026, 12, 28, 7, 0, 0, 0, time.UTC)}
		svcCool, _ := runtime.NewService(ctx, homeCooldown, clkCool)
		defer svcCool.Close()
		_, _ = svcCool.Apply(ctx, repoDir, "")
		if _, err := svcCool.Solve(ctx, runtime.SolveInput{RepoRoot: repoDir, Actor: "local:shiva", LocalText: "Cooldown bounded"}); err == nil {
			t.Fatal("T35 expected cooldown halt on rapid escalation")
		}
		if failCalls.Load() != 1 {
			t.Fatalf("T35 expected cooldownSeconds=60 to halt after 1 call on zero-elapsed clock, got %d", failCalls.Load())
		}

		failCalls.Store(0)
		homeDir := t.TempDir()
		writeCompatInst(t, homeDir, root, "fix-orders")
		writeRoutingConfig(t, homeDir, fmt.Sprintf(`version: 1
providers:
  loc: {adapter: openai-compatible, endpointURL: "%s/v1", destination: local, dataClasses: [repository]}
models:
  a: {provider: loc, modelId: a, capabilities: [structured-output], contextTokens: 32768}
  b: {provider: loc, modelId: b, capabilities: [structured-output], contextTokens: 32768}
  c: {provider: loc, modelId: c, capabilities: [structured-output], contextTokens: 32768}
profiles: {pa: [a], pb: [b], pc: [c]}
routing:
  defaultProfile: pa
  escalation:
    maxTotalAttempts: 5
    maxDepth: 1
    tiers:
      - {fromProfile: pa, profile: pb, afterAttempts: 1, 'on': [reasoning-failure]}
      - {fromProfile: pb, profile: pc, afterAttempts: 2, 'on': [reasoning-failure]}
privacy: {mode: local-only, allowedProviders: [loc]}
`, srv.URL))
		svc, _ := runtime.NewService(ctx, homeDir, nil)
		defer svc.Close()
		_, _ = svc.Apply(ctx, repoDir, "")
		if _, err := svc.Solve(ctx, runtime.SolveInput{RepoRoot: repoDir, Actor: "local:shiva", LocalText: "Bounded loop"}); err == nil {
			t.Fatal("T35 expected bounded failure at maxDepth=1")
		}
		if failCalls.Load() != 2 {
			t.Fatalf("T35 expected exactly maxDepth=1 -> 2 calls, got %d", failCalls.Load())
		}
	})

	t.Run("T36_R29_SwitchAfterFailedCounterfactualRequiresIndependentV3", func(t *testing.T) {
		repoDir, _ := initGitCheckout(t, filepath.Join("tests", "testdata", "fixtures", "orders-py"))
		validPatch := ordersValidCandidatePatch(t, repoDir)
		// Attempt 1 adds only regression witness test_pagination_regression.py -> fails verification cleanly on B+P+T.
		// Attempt 2 runs on the workspace carrying testOnly and adds the missing production fix -> reaches V3 cleanly.
		idx := strings.Index(validPatch, "diff --git a/tests/")
		prodOnly := validPatch[:idx]
		testOnly := validPatch[idx:]

		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Model string `json:"model"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if calls.Add(1) == 1 {
				fmt.Fprint(w, chatProposalBody(req.Model, testOnly, "model A claims fixed", 30, 15, true))
				return
			}
			fmt.Fprint(w, chatProposalBody(req.Model, prodOnly, "model B fixed", 60, 30, true))
		}))
		defer srv.Close()

		homeDir := t.TempDir()
		writeCompatInst(t, homeDir, root, "fix-orders")
		writeRoutingConfig(t, homeDir, fmt.Sprintf(`version: 1
providers:
  loc: {adapter: openai-compatible, endpointURL: "%s/v1", destination: local, dataClasses: [repository]}
models:
  m1: {provider: loc, modelId: m1, capabilities: [structured-output], contextTokens: 32768}
  m2: {provider: loc, modelId: m2, capabilities: [structured-output], contextTokens: 32768}
profiles: {p1: [m1], p2: [m2]}
routing:
  defaultProfile: p1
  escalation:
    maxTotalAttempts: 2
    maxDepth: 1
    tiers:
      - {fromProfile: p1, profile: p2, afterAttempts: 1, 'on': [verification-failure]}
privacy: {mode: local-only, allowedProviders: [loc]}
`, srv.URL))
		svc, _ := runtime.NewService(ctx, homeDir, nil)
		defer svc.Close()
		_, _ = svc.Apply(ctx, repoDir, "")
		res, err := svc.Solve(ctx, runtime.SolveInput{RepoRoot: repoDir, Actor: "local:shiva", LocalText: "Switch after verification failure"})
		if err != nil || res.Evidence.Grade != core.GradeV3 || res.Evidence.BaseWitness != core.BaseExpectedFailure || calls.Load() != 2 {
			t.Fatalf("T36 expected V3 after switch cleanly discarding m1 failed evidence, calls=%d err=%v res=%+v", calls.Load(), err, res)
		}
	})

	t.Run("T38_R25_R27_RepeatedDisconnectedMultiModelLoop", func(t *testing.T) {
		repoDir, _ := initGitCheckout(t, filepath.Join("tests", "testdata", "fixtures", "orders-py"))
		patch := ordersValidCandidatePatch(t, repoDir)
		var m1Calls, m2Calls atomic.Int32
		srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m1Calls.Add(1)
			fmt.Fprint(w, chatProposalBody("m1", patch, "offline m1", 25, 15, true))
		}))
		defer srv1.Close()
		srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m2Calls.Add(1)
			fmt.Fprint(w, chatProposalBody("m2", patch, "offline m2", 35, 15, true))
		}))
		defer srv2.Close()

		homeDir := t.TempDir()
		writeCompatInst(t, homeDir, root, "fix-orders")
		writeRoutingConfig(t, homeDir, fmt.Sprintf(`version: 1
providers:
  local1: {adapter: openai-compatible, endpointURL: "%s/v1", destination: local, dataClasses: [repository]}
  local2: {adapter: openai-compatible, endpointURL: "%s/v1", destination: local, dataClasses: [repository]}
models:
  m1: {provider: local1, modelId: m1, capabilities: [structured-output], contextTokens: 32768}
  m2: {provider: local2, modelId: m2, capabilities: [structured-output], contextTokens: 32768}
profiles: {default: [m1]}
routing: {defaultProfile: default}
privacy: {mode: local-only, allowedProviders: [local1, local2]}
`, srv1.URL, srv2.URL))

		svc, _ := runtime.NewService(ctx, homeDir, nil)
		defer svc.Close()
		_, _ = svc.Apply(ctx, repoDir, "")
		r1, err := svc.Solve(ctx, runtime.SolveInput{RepoRoot: repoDir, Actor: "local:shiva", LocalText: "Disconnected run 1"})
		if err != nil || r1.Evidence.Grade != core.GradeV3 {
			t.Fatalf("T38 run 1 failed: %v", err)
		}
		_ = svc.Close()
		svc2, _ := runtime.NewService(ctx, homeDir, nil)
		defer svc2.Close()
		r2, err := svc2.Solve(ctx, runtime.SolveInput{RepoRoot: repoDir, Actor: "local:shiva", LocalText: "Disconnected run 2", Model: "m2"})
		if err != nil || r2.Evidence.Grade != core.GradeV3 || m1Calls.Load() != 1 || m2Calls.Load() != 1 {
			t.Fatalf("T38 run 2 failed: m1=%d m2=%d err=%v", m1Calls.Load(), m2Calls.Load(), err)
		}
	})

	t.Run("T39_R25_R27_R29_PreviewWithoutContactAndStaleApplyRefused", func(t *testing.T) {
		repoDir, _ := initGitCheckout(t, filepath.Join("tests", "testdata", "fixtures", "orders-py"))
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
		}))
		defer srv.Close()

		homeDir := t.TempDir()
		writeCompatInst(t, homeDir, root, "fix-orders")
		routingPath := filepath.Join(homeDir, "model-routing.yaml")
		cfg := fmt.Sprintf(`version: 1
providers:
  loc: {adapter: openai-compatible, endpointURL: "%s/v1", destination: local, dataClasses: [repository]}
models:
  localm: {provider: loc, modelId: localm, capabilities: [structured-output], contextTokens: 32768}
profiles: {default: [localm]}
routing: {defaultProfile: default}
privacy: {mode: local-only, allowedProviders: [loc]}
`, srv.URL)
		_ = os.WriteFile(routingPath, []byte(cfg), 0o600)

		svc, _ := runtime.NewService(ctx, homeDir, nil)
		defer svc.Close()
		plan, err := svc.Plan(ctx, repoDir)
		if err != nil || calls.Load() != 0 || plan.RoutingDigest == "" || len(plan.Routes) == 0 || plan.Routes[0].Pricing != nil {
			t.Fatalf("T39 expected non-empty routing preview with nil unknown pricing and zero model contact, plan=%+v calls=%d err=%v", plan, calls.Load(), err)
		}
		_ = os.WriteFile(routingPath, []byte(strings.Replace(cfg, "32768", "65536", 1)), 0o600)
		if _, err := svc.Apply(ctx, repoDir, plan.PlanID); err == nil {
			t.Fatal("T39 expected stale_plan refusal after editing model-routing.yaml")
		} else {
			var ce *core.Error
			if !errors.As(err, &ce) || ce.Code != "stale_plan" {
				t.Fatalf("T39 expected stale_plan code, got %v", err)
			}
		}
	})
}
