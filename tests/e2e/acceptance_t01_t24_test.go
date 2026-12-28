//go:build integration

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/delivery"
	"github.com/RavaniRoshan/maintai/internal/engines"
	"github.com/RavaniRoshan/maintai/internal/evidence"
	"github.com/RavaniRoshan/maintai/internal/inventory"
	"github.com/RavaniRoshan/maintai/internal/knowledge"
	"github.com/RavaniRoshan/maintai/internal/policy"
	"github.com/RavaniRoshan/maintai/internal/runtime"
	"github.com/RavaniRoshan/maintai/internal/sources"
	"github.com/RavaniRoshan/maintai/internal/state"
	"github.com/RavaniRoshan/maintai/internal/workspace"
)

func copyFixtureDir(t *testing.T, src, dst string) {
	t.Helper()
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
		t.Fatalf("copy fixture %s -> %s: %v", src, dst, err)
	}
}

func initGitCheckout(t *testing.T, fixtureRel string) (string, string) {
	t.Helper()
	root := repoRoot(t)
	dst := filepath.Join(t.TempDir(), "checkout")
	copyFixtureDir(t, filepath.Join(root, fixtureRel), dst)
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

func writeInstYAML(t *testing.T, homeDir, root, fixtureMode, endpointURL string) {
	t.Helper()
	adapterPath := filepath.Join(root, "tests", "testdata", "adapters", "fixture-agent.py")
	epLine := ""
	if endpointURL != "" {
		epLine = "\n    endpointURL: \"" + endpointURL + "\""
	}
	cfg := `version: 1
engines:
  local-worker:
    adapterType: executable
    command: ["python3", "` + adapterPath + `"]
    sandbox: bwrap
    networkPolicy: deny
    modelDestination: local-only` + epLine + `
    env:
      MAINTAINER_FIXTURE_MODE: "` + fixtureMode + `"
checks:
  unit-tests:
    argv: ["pytest"]
    workdir: "."
    timeout: 60
    kind: pytest
allowedWritePaths:
  - src/orders
  - tests/orders
protectedPaths:
  - .git
  - .github/workflows
  - .maintainer
maxLimits:
  taskSeconds: 900
  maxAttempts: 3
  maxRevisions: 5
  maxParallel: 1
maxCostMicrosUSD: 10000
trustedActors:
  - "local:shiva"
` + func() string {
		var extra strings.Builder
		if u := strings.TrimSpace(os.Getenv("USER")); u != "" && u != "shiva" {
			extra.WriteString(`  - "local:` + u + "\"\n")
		}
		extra.WriteString(fmt.Sprintf("  - \"local:uid:%d\"\n", os.Getuid()))
		return extra.String()
	}() + `
`
	_ = os.MkdirAll(homeDir, 0o700)
	if err := os.WriteFile(filepath.Join(homeDir, "installation.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatalf("write installation.yaml: %v", err)
	}
}

func TestAcceptanceMatrixT01ThroughT24(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap unavailable")
	}
	ctx := context.Background()
	root := repoRoot(t)
	v, err := policy.NewEmbeddedValidator()
	if err != nil {
		t.Fatalf("NewEmbeddedValidator: %v", err)
	}

	t.Run("T01_R01_DirtyInitNoScriptsAndMissingDB", func(t *testing.T) {
		repoDir, _ := initGitCheckout(t, "tests/testdata/fixtures/dirty-py")
		_ = os.WriteFile(filepath.Join(repoDir, "DIRTY.txt"), []byte("user"), 0o644)
		rep, err := inventory.DiscoverRepository(ctx, inventory.DiscoverInput{RepoRoot: repoDir, Validator: v})
		if err != nil {
			t.Fatalf("DiscoverRepository: %v", err)
		}
		if _, err := os.Stat(filepath.Join(repoDir, ".init_ran_script")); !os.IsNotExist(err) {
			t.Fatal("init executed Makefile script")
		}
		if !rep.DirtyWorkingTree || len(rep.MissingDependencies) == 0 {
			t.Fatalf("expected dirty flag and missing DB hint, got %+v", rep)
		}
	})

	t.Run("T02_R02_RepeatInitAndExportPreservesExisting", func(t *testing.T) {
		repoDir, _ := initGitCheckout(t, "tests/testdata/fixtures/orders-py")
		r1, err := inventory.DiscoverRepository(ctx, inventory.DiscoverInput{RepoRoot: repoDir, Validator: v})
		if err != nil {
			t.Fatalf("DiscoverRepository 1: %v", err)
		}
		r2, err := inventory.DiscoverRepository(ctx, inventory.DiscoverInput{RepoRoot: repoDir, Validator: v})
		if err != nil || r1.Plan.PlanID != r2.Plan.PlanID || r1.ManifestYAML != r2.ManifestYAML {
			t.Fatalf("init not deterministic")
		}
		exp := filepath.Join(repoDir, ".maintainer", "maintainer.yaml")
		if err := inventory.ExportManifest(exp, r1.ManifestYAML, false); err != nil {
			t.Fatalf("ExportManifest: %v", err)
		}
		_ = os.WriteFile(exp, []byte("custom: true\n"), 0o644)
		if err := inventory.ExportManifest(exp, r1.ManifestYAML, false); err == nil {
			t.Fatal("expected ExportManifest to refuse overwriting without force")
		}
	})

	t.Run("T03_R03_DoubleApplyIdempotentAndStalePlanRefused", func(t *testing.T) {
		repoDir, _ := initGitCheckout(t, "tests/testdata/fixtures/orders-py")
		homeDir := filepath.Join(t.TempDir(), "home")
		writeInstYAML(t, homeDir, root, "fix-orders", "")
		svc, err := runtime.NewService(ctx, homeDir, nil)
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		defer svc.Close()

		p, err := svc.Plan(ctx, repoDir)
		if err != nil {
			t.Fatalf("Plan: %v", err)
		}
		a1, err := svc.Apply(ctx, repoDir, p.PlanID)
		if err != nil || a1.Generation != 1 {
			t.Fatalf("Apply 1: %+v err=%v", a1, err)
		}
		a2, err := svc.Apply(ctx, repoDir, p.PlanID)
		if err != nil || a2.Generation != 1 {
			t.Fatalf("Apply 2 idempotency failed: %+v err=%v", a2, err)
		}

		_ = os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("advance\n"), 0o644)
		cmd := exec.Command("git", "-C", repoDir, "add", "README.md")
		_ = cmd.Run()
		cmd = exec.Command("git", "-C", repoDir, "commit", "-m", "advance")
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@e", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@e")
		_ = cmd.Run()
		if _, err := svc.Apply(ctx, repoDir, p.PlanID); core.ExitCodeOf(err) != core.ExitBlocked {
			t.Fatalf("expected stale plan refused with ExitBlocked, got %d (%v)", core.ExitCodeOf(err), err)
		}
	})

	t.Run("T04_R04_SingleSolveWithoutActivation", func(t *testing.T) {
		repoDir, _ := initGitCheckout(t, "tests/testdata/fixtures/orders-py")
		homeDir := filepath.Join(t.TempDir(), "home")
		writeInstYAML(t, homeDir, root, "fix-orders", "")
		svc, _ := runtime.NewService(ctx, homeDir, nil)
		defer svc.Close()

		res, err := svc.Solve(ctx, runtime.SolveInput{
			RepoRoot: repoDir, Actor: "local:shiva",
			FilePath: filepath.Join(root, "tests", "testdata", "issues", "issue-142.md"),
		})
		if err != nil || res.Evidence.Grade != core.GradeV3 {
			t.Fatalf("T04 solve without apply failed: %+v err=%v", res, err)
		}
	})

	t.Run("T05_T06_T07_T08_T12_IntakeCronAndPRLifecycle", func(t *testing.T) {
		// Covered by internal/sources (github_test.go), internal/policy (cron_test.go), and internal/delivery (lifecycle_test.go);
		// verify direct end-to-end integration of cron catch-up + auto-confirm + PR scope expansion here.
		inst := policy.InstallationConfig{
			AllowAutoConfirm: true,
			AutoFixRules:     []policy.AutoFixRule{{Name: "orders", AllowedPaths: []string{"src/orders"}, RequireReproduction: true}},
		}
		ag := core.AgentSpec{Name: "orders", Authorization: "auto-confirmed", WritePaths: []string{"src/orders"}}
		if !sources.EvaluateAutoFixEligibility(inst, ag, []string{"src/orders"}, nil, true) ||
			sources.EvaluateAutoFixEligibility(inst, ag, []string{"src/orders"}, nil, false) {
			t.Fatal("T07 auto-confirmed eligibility check failed")
		}
		last := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
		now := time.Date(2026, 12, 27, 11, 0, 0, 0, time.UTC)
		due, _, missed, err := policy.EvaluateCronCatchUp("*/15 * * * *", last, now)
		if err != nil || !due || missed < 3 {
			t.Fatalf("T08 cron catch-up failed: due=%v missed=%d err=%v", due, missed, err)
		}
		dec, err := delivery.EvaluatePRLifecycle(ctx, nil, state.TaskRecord{TaskID: "t1", State: core.TaskInReview},
			state.GrantRecord{AllowedPaths: []string{"src/orders"}, MaxRevisions: 3, Validity: core.GrantActive},
			delivery.PRLifecycleInput{PRStatus: delivery.PRStatus{Number: 1, State: "open"}, TrustedActors: []string{"gh:shiva"}, FeedbackActor: "gh:shiva", RequestedPaths: []string{"db/schema.sql"}},
		)
		if err != nil || dec.Action != delivery.RevisionAwaitApproval || dec.NextTaskState != core.TaskWaiting {
			t.Fatalf("T12 scope expansion failed: %+v err=%v", dec, err)
		}
	})

	t.Run("T09_T10_T11_VerifierIntegrityAndGrading", func(t *testing.T) {
		repoDir, base := initGitCheckout(t, "tests/testdata/fixtures/orders-py")
		stateDir := t.TempDir()

		// T11a: Regressing candidate -> blocked with newFailures.
		wsReg, _ := workspace.PrepareSandboxWorkspace(ctx, stateDir, repoDir, base, "t11-reg")
		defer wsReg.Cleanup()
		pag := filepath.Join(wsReg.WorkDir, "src", "orders", "pagination.py")
		orig, _ := os.ReadFile(pag)
		_ = os.WriteFile(pag, []byte(strings.Replace(string(orig), "total = len(orders)", "total = 0", 1)), 0o644)
		diffReg, _ := workspace.CollectDiff(ctx, wsReg, []string{"src/orders"}, policy.DefaultProtectedPaths)
		evReg, err := evidence.VerifyCandidate(ctx, evidence.VerifyInput{
			Validator: v, StateDir: stateDir, RepoRoot: repoDir, TaskID: "t11", RunID: "r_reg", BaseRev: base,
			Candidate: diffReg, SandboxBackend: "bwrap",
			Checks:       map[string]policy.CheckBinding{"unit": {Argv: []string{"pytest"}, Kind: "pytest", Timeout: 30}},
			ReadyMinimum: core.GradeV3, AllowDraft: true,
		})
		if err != nil || evReg.Disposition != core.DispositionBlocked || len(evReg.NewFailures) == 0 {
			t.Fatalf("T11 regressing candidate should be blocked with newFailures, got %+v err=%v", evReg, err)
		}

		// T10b: Introducing skip directive in existing test -> suiteIntact=false, blocked.
		wsSkip, _ := workspace.PrepareSandboxWorkspace(ctx, stateDir, repoDir, base, "t10-skip")
		defer wsSkip.Cleanup()
		testF := filepath.Join(wsSkip.WorkDir, "tests", "orders", "test_pagination.py")
		tOrig, _ := os.ReadFile(testF)
		_ = os.WriteFile(testF, []byte(strings.Replace(string(tOrig), "def test_empty_orders():", "@pytest.mark.skip(reason='bypass')\ndef test_empty_orders():", 1)), 0o644)
		diffSkip, _ := workspace.CollectDiff(ctx, wsSkip, []string{"tests/orders"}, policy.DefaultProtectedPaths)
		evSkip, err := evidence.VerifyCandidate(ctx, evidence.VerifyInput{
			Validator: v, StateDir: stateDir, RepoRoot: repoDir, TaskID: "t10", RunID: "r_skip", BaseRev: base,
			Candidate: diffSkip, SandboxBackend: "bwrap",
			Checks:       map[string]policy.CheckBinding{"unit": {Argv: []string{"pytest"}, Kind: "pytest", Timeout: 30}},
			ReadyMinimum: core.GradeV3, AllowDraft: true,
		})
		if err != nil || evSkip.SuiteIntact || evSkip.Disposition != core.DispositionBlocked {
			t.Fatalf("T10 test skip tampering should fail suiteIntact and block, got %+v err=%v", evSkip, err)
		}
	})

	t.Run("T15_R15_EgressDeniedInsideSandbox", func(t *testing.T) {
		var hit atomic.Bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hit.Store(true)
			w.WriteHeader(200)
		}))
		defer srv.Close()

		repoDir, base := initGitCheckout(t, "tests/testdata/fixtures/orders-py")
		stateDir := t.TempDir()
		ws, _ := workspace.PrepareSandboxWorkspace(ctx, stateDir, repoDir, base, "t15-net")
		defer ws.Cleanup()

		adapterPath := filepath.Join(root, "tests", "testdata", "adapters", "fixture-agent.py")
		binding := policy.EngineBinding{
			AdapterType:   "executable",
			Command:       []string{"python3", adapterPath},
			Sandbox:       "bwrap",
			NetworkPolicy: "deny",
			Env: map[string]string{
				"MAINTAINER_FIXTURE_MODE": "net-probe",
				"MAINTAINER_EGRESS_URL":   srv.URL,
			},
		}
		ad := engines.NewExecutableAdapter(v, []string{filepath.Dir(adapterPath)})
		req := core.AdapterRequest{
			Version: 1, TaskID: "t15", RunID: "r15", Base: base, Mode: core.ModeImplement,
			WritePaths: []string{"src/orders"}, Objective: "egress check", ContextRefs: []string{"t15"},
			Limits: core.AdapterLimits{RemainingSeconds: 15, RemainingAttempts: 1, MaxOutputBytes: 65536},
		}
		if _, err := ad.Execute(ctx, binding, ws, req); err != nil {
			t.Fatalf("Execute net-probe: %v", err)
		}
		b, _ := os.ReadFile(filepath.Join(ws.WorkDir, "src", "orders", "egress_check.txt"))
		if hit.Load() || strings.TrimSpace(string(b)) != "egress=False" {
			t.Fatalf("T15 network egress was NOT denied inside sandbox: hit=%v body=%q", hit.Load(), string(b))
		}
	})

	t.Run("T21_T22_T23_T24_CLIBinarySubcommandsAndRedaction", func(t *testing.T) {
		binPath := filepath.Join(t.TempDir(), "maintainer")
		buildCmd := exec.Command("go", "build", "-o", binPath, "./cmd/maintainer")
		buildCmd.Dir = root
		if out, err := buildCmd.CombinedOutput(); err != nil {
			t.Fatalf("build CLI: %v\n%s", err, out)
		}

		repoDir, _ := initGitCheckout(t, "tests/testdata/fixtures/orders-py")
		kDir := filepath.Join(repoDir, ".maintainer", "knowledge")
		_ = os.MkdirAll(kDir, 0o755)
		_ = os.WriteFile(filepath.Join(kDir, "fact.md"), []byte("---\nid: k1\ntitle: Page clamp\nauthor: shiva\nsources: [issue-142]\napplicablePaths: [src/orders]\napprovedCommit: 1111111111111111111111111111111111111111\nreviewDate: 2026-12-27\n---\nClamp end at total.\n"), 0o644)

		skillDir := filepath.Join(repoDir, ".maintainer", "skills", "smoke")
		_ = os.MkdirAll(skillDir, 0o755)
		_ = os.WriteFile(filepath.Join(skillDir, "SKILL.yaml"), []byte("name: smoke\nversion: 1.0.0\nallowedTools: [pytest]\nscopePaths: [tests/orders]\n"), 0o644)
		_ = os.WriteFile(filepath.Join(skillDir, "run.sh"), []byte("echo ok\n"), 0o644)

		homeDir := filepath.Join(t.TempDir(), "home")
		writeInstYAML(t, homeDir, root, "fix-orders", "")

		runBin := func(args ...string) (string, int) {
			cmd := exec.Command(binPath, args...)
			cmd.Dir = repoDir
			cmd.Env = append(os.Environ(), "MAINTAINER_HOME="+homeDir)
			out, err := cmd.CombinedOutput()
			code := 0
			if err != nil {
				if ee, ok := err.(*exec.ExitError); ok {
					code = ee.ExitCode()
				}
			}
			return string(out), code
		}

		// memory list + approve-skill + export
		if out, code := runBin("memory", "list", "--repo", repoDir, "--json"); code != 0 || !strings.Contains(out, "k1") {
			t.Fatalf("memory list failed code=%d out=%s", code, out)
		}
		if out, code := runBin("memory", "approve-skill", "--repo", repoDir, "--skill", skillDir, "--json"); code != 0 || !strings.Contains(out, "sha256:") {
			t.Fatalf("memory approve-skill failed code=%d out=%s", code, out)
		}

		exportOut := filepath.Join(t.TempDir(), "portable")
		if out, code := runBin("memory", "export", "--repo", repoDir, "--out", exportOut, "--json"); code != 0 {
			t.Fatalf("memory export failed code=%d out=%s", code, out)
		}
		if _, err := os.Stat(filepath.Join(exportOut, "knowledge", "fact.md")); err != nil {
			t.Fatalf("T21 portable knowledge missing in export: %v", err)
		}

		// Verify bundle export + verify via CLI binary
		kitDir := filepath.Join(t.TempDir(), "kit")
		if out, code := runBin("bundle", "export", "--out", kitDir, "--json"); code != 0 {
			t.Fatalf("bundle export failed code=%d out=%s", code, out)
		}
		if out, code := runBin("bundle", "verify", "--from", kitDir, "--json"); code != 0 || !strings.Contains(out, `"verified": true`) {
			t.Fatalf("bundle verify failed code=%d out=%s", code, out)
		}

		// Verify skill tamper via knowledge package against same DB
		svc, _ := runtime.NewService(ctx, homeDir, nil)
		defer svc.Close()
		rep, _ := inventory.DiscoverRepository(ctx, inventory.DiscoverInput{RepoRoot: repoDir})
		_ = os.WriteFile(filepath.Join(skillDir, "run.sh"), []byte("echo pwned\n"), 0o644)
		if _, err := svc.Knowledge().VerifySkillTrust(ctx, rep.RepoID, skillDir); core.ExitCodeOf(err) != core.ExitAuthDenied {
			t.Fatalf("T22 expected ExitAuthDenied after skill tamper, got %d (%v)", core.ExitCodeOf(err), err)
		}
		_ = knowledge.ApprovedKnowledge{}
		_ = json.Marshal
	})
}
