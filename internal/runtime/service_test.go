package runtime

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RavaniRoshan/maintai/internal/core"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func initOrdersFixtureRepo(t *testing.T) string {
	t.Helper()
	src := filepath.Join(repoRoot(t), "tests", "testdata", "fixtures", "orders-py")
	dst := filepath.Join(t.TempDir(), "orders-repo")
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
		t.Fatalf("copyTree: %v", err)
	}
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dst}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@e", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@e")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-b", "main")
	git("add", ".")
	git("commit", "-m", "base")
	return dst
}

func writeTestInstallationConfig(t *testing.T, homeDir, root, fixtureMode string) {
	t.Helper()
	adapterPath := filepath.Join(root, "tests", "testdata", "adapters", "fixture-agent.py")
	cfg := `version: 1
engines:
  local-worker:
    adapterType: executable
    command: ["python3", "` + adapterPath + `"]
    sandbox: bwrap
    networkPolicy: deny
    modelDestination: local-only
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
  maxAttempts: 2
  maxRevisions: 5
  maxParallel: 1
trustedActors:
  - "local:shiva"
`
	if err := os.MkdirAll(homeDir, 0o700); err != nil {
		t.Fatalf("mkdir homeDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(homeDir, "installation.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatalf("write installation.yaml: %v", err)
	}
}

func TestEndToEndRuntimeInitPlanApplySolveStatusLogs(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap unavailable")
	}
	ctx := context.Background()
	root := repoRoot(t)
	repoDir := initOrdersFixtureRepo(t)
	homeDir := filepath.Join(t.TempDir(), "maintainer-home")
	writeTestInstallationConfig(t, homeDir, root, "fix-orders")

	svc, err := NewService(ctx, homeDir, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	// 1. Init (read-only)
	initRes, err := svc.Init(ctx, repoDir, "", false)
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	if !initRes.Plan.Ready {
		t.Fatalf("expected ready plan, blockers=%v", initRes.Plan.Blockers)
	}

	// 2. Plan & Apply idempotency
	planRes, err := svc.Plan(ctx, repoDir)
	if err != nil || planRes.PlanID != initRes.Plan.PlanID {
		t.Fatalf("Plan mismatch: %+v err=%v", planRes, err)
	}
	apply1, err := svc.Apply(ctx, repoDir, planRes.PlanID)
	if err != nil || apply1.Generation != 1 {
		t.Fatalf("Apply 1: %+v err=%v", apply1, err)
	}
	apply2, err := svc.Apply(ctx, repoDir, planRes.PlanID)
	if err != nil || apply2.Generation != 1 {
		t.Fatalf("Apply 2 should be idempotent at gen 1: %+v err=%v", apply2, err)
	}

	// 3. Solve issue-142.md
	issueFile := filepath.Join(root, "tests", "testdata", "issues", "issue-142.md")
	solveRes, err := svc.Solve(ctx, SolveInput{
		RepoRoot: repoDir,
		Actor:    "local:shiva",
		FilePath: issueFile,
	})
	if err != nil {
		t.Fatalf("Solve: %v", err)
	}
	if solveRes.Evidence.Grade != core.GradeV3 || solveRes.Evidence.Disposition != core.DispositionReady {
		t.Fatalf("expected V3 ready, got %+v", solveRes.Evidence)
	}
	if _, err := os.Stat(solveRes.Bundle.PatchPath); err != nil {
		t.Fatalf("missing exported patch.diff: %v", err)
	}

	// Verify transient workspace was cleaned up (no leftover directories under workspaces/ or runs/).
	entries, _ := os.ReadDir(filepath.Join(homeDir, "workspaces", "runs"))
	if len(entries) != 0 {
		t.Fatalf("expected transient run workspaces cleaned up, found %d entries", len(entries))
	}

	// 4. Status & Logs persist across fresh service reopen
	_ = svc.Close()
	svc2, err := NewService(ctx, homeDir, nil)
	if err != nil {
		t.Fatalf("reopen NewService: %v", err)
	}
	defer svc2.Close()

	statusRes, err := svc2.Status(ctx, repoDir)
	if err != nil || len(statusRes.Tasks) != 1 || statusRes.Tasks[0].TaskID != solveRes.Task.TaskID {
		t.Fatalf("Status after reopen: %+v err=%v", statusRes, err)
	}
	logsRes, err := svc2.Logs(ctx, solveRes.Task.TaskID)
	if err != nil || len(logsRes.Audit) == 0 {
		t.Fatalf("Logs after reopen: %+v err=%v", logsRes, err)
	}

	// 5. Blocked candidate (tamper-test) stops publication and returns ExitBlocked.
	homeBlocked := filepath.Join(t.TempDir(), "maintainer-blocked")
	writeTestInstallationConfig(t, homeBlocked, root, "tamper-test")
	svcB, err := NewService(ctx, homeBlocked, nil)
	if err != nil {
		t.Fatalf("NewService blocked: %v", err)
	}
	defer svcB.Close()
	if _, err := svcB.Init(ctx, repoDir, "", false); err != nil {
		t.Fatalf("Init blocked: %v", err)
	}
	if _, err := svcB.Apply(ctx, repoDir, ""); err != nil {
		t.Fatalf("Apply blocked: %v", err)
	}
	if _, err := svcB.Solve(ctx, SolveInput{RepoRoot: repoDir, Actor: "local:shiva", FilePath: issueFile}); core.ExitCodeOf(err) != core.ExitBlocked {
		t.Fatalf("expected ExitBlocked on tampered test, got %d (%v)", core.ExitCodeOf(err), err)
	}
	tasksB, _ := svcB.Status(ctx, repoDir)
	if len(tasksB.Tasks) != 1 || !strings.Contains(tasksB.Tasks[0].CheckpointJSON, "blocked") {
		t.Fatalf("expected blocked checkpoint persisted, got %+v", tasksB.Tasks)
	}

	// 6. Stale plan ID rejected after repository commit changes (T03).
	if err := os.WriteFile(filepath.Join(repoDir, "CHANGELOG.md"), []byte("v2\n"), 0o644); err != nil {
		t.Fatalf("write changelog: %v", err)
	}
	gitAddCommit := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@e", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@e")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	gitAddCommit("add", "CHANGELOG.md")
	gitAddCommit("commit", "-m", "advance base")
	if _, err := svc.Apply(ctx, repoDir, planRes.PlanID); core.ExitCodeOf(err) != core.ExitBlocked {
		t.Fatalf("expected ExitBlocked for stale plan after base commit moved, got %d (%v)", core.ExitCodeOf(err), err)
	}
}
