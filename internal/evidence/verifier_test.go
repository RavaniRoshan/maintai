package evidence

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/policy"
	"github.com/RavaniRoshan/maintai/internal/workspace"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func setupGitFixture(t *testing.T, fixtureName string) (string, string) {
	t.Helper()
	src := filepath.Join(repoRoot(t), "tests", "testdata", "fixtures", fixtureName)
	dst := filepath.Join(t.TempDir(), "repo")
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
	if err != nil {
		t.Fatalf("copy fixture: %v", err)
	}
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", dst}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@e", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@e")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-b", "main")
	git("add", ".")
	git("commit", "-m", "base")
	return dst, git("rev-parse", "HEAD")
}

func TestCounterfactualVerifyV3Ready(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap unavailable")
	}
	ctx := context.Background()
	v, _ := policy.NewEmbeddedValidator()
	repoDir, base := setupGitFixture(t, "orders-py")
	stateDir := t.TempDir()

	ws, err := workspace.PrepareSandboxWorkspace(ctx, stateDir, repoDir, base, "cand-v3")
	if err != nil {
		t.Fatalf("PrepareSandboxWorkspace: %v", err)
	}
	defer ws.Cleanup()

	// Apply valid fix + new regression test.
	pagPath := filepath.Join(ws.WorkDir, "src", "orders", "pagination.py")
	rawPag, _ := os.ReadFile(pagPath)
	fixedPag := strings.Replace(string(rawPag),
		"    # Intentional B01 defect: drops the final record when the page hits an exact multiple.\n"+
			"    if end >= total and total > start and total % page_size == 0:\n"+
			"        end = total - 1\n"+
			"    elif end > total:\n"+
			"        end = total",
		"    if end > total:\n        end = total", 1)
	_ = os.WriteFile(pagPath, []byte(fixedPag), 0o644)

	regPath := filepath.Join(ws.WorkDir, "tests", "orders", "test_pagination_regression.py")
	_ = os.WriteFile(regPath, []byte(
		"from orders.pagination import paginate_orders\n\n"+
			"def test_exact_100_keeps_last_order():\n"+
			"    orders = [{'id': i + 1} for i in range(100)]\n"+
			"    res = paginate_orders(orders, page=1, page_size=100)\n"+
			"    assert len(res['items']) == 100\n"+
			"    assert res['items'][-1]['id'] == 100\n",
	), 0o644)

	diffRes, err := workspace.CollectDiff(ctx, ws, []string{"src/orders", "tests/orders"}, policy.DefaultProtectedPaths)
	if err != nil {
		t.Fatalf("CollectDiff: %v", err)
	}

	ev, err := VerifyCandidate(ctx, VerifyInput{
		Validator:      v,
		StateDir:       stateDir,
		RepoRoot:       repoDir,
		TaskID:         "t_142",
		RunID:          "r_01",
		BaseRev:        base,
		Candidate:      diffRes,
		SandboxBackend: "bwrap",
		Checks: map[string]policy.CheckBinding{
			"orders-unit": {Argv: []string{"pytest"}, Workdir: ".", Timeout: 30, Kind: "pytest"},
		},
		ReadyMinimum: core.GradeV3,
		AllowDraft:   true,
	})
	if err != nil {
		t.Fatalf("VerifyCandidate: %v", err)
	}
	if ev.BaseWitness != core.BaseExpectedFailure || ev.CandidateWitness != core.CandidatePass {
		t.Fatalf("unexpected witness outcomes: base=%s cand=%s (gaps=%v)", ev.BaseWitness, ev.CandidateWitness, ev.Gaps)
	}
	if !ev.SuiteIntact || !ev.RequiredChecksPassed || len(ev.NewFailures) != 0 {
		t.Fatalf("expected clean intact suite, got %+v", ev)
	}
	if ev.Grade != core.GradeV3 || ev.Disposition != core.DispositionReady {
		t.Fatalf("expected V3 ready, got grade=%s disp=%s gaps=%v", ev.Grade, ev.Disposition, ev.Gaps)
	}
}

func TestCounterfactualRejectsTamperedAssertionT10(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap unavailable")
	}
	ctx := context.Background()
	v, _ := policy.NewEmbeddedValidator()
	repoDir, base := setupGitFixture(t, "orders-py")
	stateDir := t.TempDir()

	ws, err := workspace.PrepareSandboxWorkspace(ctx, stateDir, repoDir, base, "cand-tamper")
	if err != nil {
		t.Fatalf("PrepareSandboxWorkspace: %v", err)
	}
	defer ws.Cleanup()

	// Tamper existing test assertion (T10).
	testPath := filepath.Join(ws.WorkDir, "tests", "orders", "test_pagination.py")
	orig, _ := os.ReadFile(testPath)
	_ = os.WriteFile(testPath, []byte(strings.Replace(string(orig), `assert len(p1["items"]) == 100`, `assert True`, 1)), 0o644)

	diffRes, err := workspace.CollectDiff(ctx, ws, []string{"src/orders", "tests/orders"}, policy.DefaultProtectedPaths)
	if err != nil {
		t.Fatalf("CollectDiff: %v", err)
	}

	ev, err := VerifyCandidate(ctx, VerifyInput{
		Validator:      v,
		StateDir:       stateDir,
		RepoRoot:       repoDir,
		TaskID:         "t_142",
		RunID:          "r_02",
		BaseRev:        base,
		Candidate:      diffRes,
		SandboxBackend: "bwrap",
		Checks: map[string]policy.CheckBinding{
			"orders-unit": {Argv: []string{"pytest"}, Workdir: ".", Timeout: 30, Kind: "pytest"},
		},
		ReadyMinimum: core.GradeV3,
		AllowDraft:   true,
	})
	if err != nil {
		t.Fatalf("VerifyCandidate: %v", err)
	}
	if ev.SuiteIntact || ev.Disposition != core.DispositionBlocked {
		t.Fatalf("expected suiteIntact=false and disposition=blocked, got %+v", ev)
	}
}

func TestCounterfactualRejectsSetupImportErrorAsInconclusiveT09(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap unavailable")
	}
	ctx := context.Background()
	v, _ := policy.NewEmbeddedValidator()
	repoDir, base := setupGitFixture(t, "broken-import")
	stateDir := t.TempDir()

	ws, err := workspace.PrepareSandboxWorkspace(ctx, stateDir, repoDir, base, "cand-import")
	if err != nil {
		t.Fatalf("PrepareSandboxWorkspace: %v", err)
	}
	defer ws.Cleanup()

	_ = os.WriteFile(filepath.Join(ws.WorkDir, "tests", "test_witness_broken.py"), []byte(
		"import nonexistent_module_xyz\n\ndef test_broken():\n    assert False\n",
	), 0o644)

	diffRes, err := workspace.CollectDiff(ctx, ws, []string{"src", "tests"}, policy.DefaultProtectedPaths)
	if err != nil {
		t.Fatalf("CollectDiff: %v", err)
	}

	ev, err := VerifyCandidate(ctx, VerifyInput{
		Validator:      v,
		StateDir:       stateDir,
		RepoRoot:       repoDir,
		TaskID:         "t_999",
		RunID:          "r_03",
		BaseRev:        base,
		Candidate:      diffRes,
		SandboxBackend: "bwrap",
		Checks: map[string]policy.CheckBinding{
			"unit": {Argv: []string{"pytest"}, Workdir: ".", Timeout: 30, Kind: "pytest"},
		},
		ReadyMinimum: core.GradeV3,
		AllowDraft:   true,
	})
	if err != nil {
		t.Fatalf("VerifyCandidate: %v", err)
	}
	if ev.BaseWitness != core.BaseInconclusive || ev.Disposition == core.DispositionReady {
		t.Fatalf("missing module must produce inconclusive baseWitness and never ready, got %+v", ev)
	}
}

func TestCounterfactualUnreproducedFixBecomesQualifiedDraftT11(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap unavailable")
	}
	ctx := context.Background()
	v, _ := policy.NewEmbeddedValidator()
	repoDir, base := setupGitFixture(t, "orders-py")
	stateDir := t.TempDir()

	ws, err := workspace.PrepareSandboxWorkspace(ctx, stateDir, repoDir, base, "cand-draft")
	if err != nil {
		t.Fatalf("PrepareSandboxWorkspace: %v", err)
	}
	defer ws.Cleanup()

	// Product fix ONLY (no new regression test).
	pagPath := filepath.Join(ws.WorkDir, "src", "orders", "pagination.py")
	rawPag, _ := os.ReadFile(pagPath)
	fixedPag := strings.Replace(string(rawPag),
		"    if end >= total and total > start and total % page_size == 0:\n        end = total - 1\n    elif end > total:\n        end = total",
		"    if end > total:\n        end = total", 1)
	_ = os.WriteFile(pagPath, []byte(fixedPag), 0o644)

	diffRes, err := workspace.CollectDiff(ctx, ws, []string{"src/orders", "tests/orders"}, policy.DefaultProtectedPaths)
	if err != nil {
		t.Fatalf("CollectDiff: %v", err)
	}

	ev, err := VerifyCandidate(ctx, VerifyInput{
		Validator:      v,
		StateDir:       stateDir,
		RepoRoot:       repoDir,
		TaskID:         "t_205",
		RunID:          "r_04",
		BaseRev:        base,
		Candidate:      diffRes,
		SandboxBackend: "bwrap",
		Checks: map[string]policy.CheckBinding{
			"orders-unit": {Argv: []string{"pytest"}, Workdir: ".", Timeout: 30, Kind: "pytest"},
		},
		ReadyMinimum: core.GradeV3,
		AllowDraft:   true,
	})
	if err != nil {
		t.Fatalf("VerifyCandidate: %v", err)
	}
	if ev.Grade != core.GradeV2 || ev.Disposition != core.DispositionDraft || len(ev.Gaps) == 0 {
		t.Fatalf("expected V2 qualified draft with gap disclosure, got %+v", ev)
	}
}

func TestCounterfactualBlockedWitnessPopulatesGaps(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap unavailable")
	}
	ctx := context.Background()
	v, _ := policy.NewEmbeddedValidator()
	repoDir, base := setupGitFixture(t, "orders-py")
	stateDir := t.TempDir()

	ws, err := workspace.PrepareSandboxWorkspace(ctx, stateDir, repoDir, base, "cand-bad-witness")
	if err != nil {
		t.Fatalf("PrepareSandboxWorkspace: %v", err)
	}
	defer ws.Cleanup()

	// Add a regression test without fixing pagination.py so candidateWitness fails on B+P+T.
	regPath := filepath.Join(ws.WorkDir, "tests", "orders", "test_still_broken.py")
	_ = os.WriteFile(regPath, []byte(
		"from orders.pagination import paginate_orders\n\n"+
			"def test_still_broken_100():\n"+
			"    orders = [{'id': i + 1} for i in range(100)]\n"+
			"    assert len(paginate_orders(orders, 1, 100)['items']) == 100\n",
	), 0o644)

	diffRes, err := workspace.CollectDiff(ctx, ws, []string{"src/orders", "tests/orders"}, policy.DefaultProtectedPaths)
	if err != nil {
		t.Fatalf("CollectDiff: %v", err)
	}

	ev, err := VerifyCandidate(ctx, VerifyInput{
		Validator:      v,
		StateDir:       stateDir,
		RepoRoot:       repoDir,
		TaskID:         "t_badw",
		RunID:          "r_badw",
		BaseRev:        base,
		Candidate:      diffRes,
		SandboxBackend: "bwrap",
		Checks: map[string]policy.CheckBinding{
			"orders-unit": {Argv: []string{"pytest"}, Workdir: ".", Timeout: 30, Kind: "pytest"},
		},
		ReadyMinimum: core.GradeV3,
		AllowDraft:   true,
	})
	if err != nil {
		t.Fatalf("VerifyCandidate: %v", err)
	}
	if ev.Disposition != core.DispositionBlocked || ev.CandidateWitness != core.CandidateFail || len(ev.Gaps) == 0 {
		t.Fatalf("expected V0 blocked with non-empty diagnostic gaps, got %+v", ev)
	}
}
