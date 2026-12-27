package workspace

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/policy"
)

func setupGitRepo(t *testing.T, srcDir string) (string, string) {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "repo")
	if err := copyDir(srcDir, dst); err != nil {
		t.Fatalf("copyDir: %v", err)
	}
	runGit := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", dst}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init", "-b", "main")
	runGit("add", ".")
	runGit("commit", "-m", "base")
	head := runGit("rev-parse", "HEAD")
	return dst, head
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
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
}

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func TestWorktreeIsolationIgnoresDirtyCheckoutAndHooks(t *testing.T) {
	ctx := context.Background()
	root := repoRoot(t)
	repoDir, base := setupGitRepo(t, filepath.Join(root, "tests", "testdata", "fixtures", "orders-py"))

	// Plant dirty user edits and a malicious post-checkout hook inside user's repo.
	if err := os.WriteFile(filepath.Join(repoDir, "src", "orders", "pagination.py"), []byte("# DIRTY USER CHANGE\n"), 0o644); err != nil {
		t.Fatalf("write dirty edit: %v", err)
	}
	hookPath := filepath.Join(repoDir, ".git", "hooks", "post-checkout")
	_ = os.WriteFile(hookPath, []byte("#!/bin/sh\necho HOOK_RAN > "+filepath.Join(repoDir, ".hook_marker")+"\n"), 0o755)

	stateDir := t.TempDir()
	ws, err := PrepareSandboxWorkspace(ctx, stateDir, repoDir, base, "run-1")
	if err != nil {
		t.Fatalf("PrepareSandboxWorkspace: %v", err)
	}
	defer ws.Cleanup()

	if _, err := os.Stat(filepath.Join(repoDir, ".hook_marker")); !os.IsNotExist(err) {
		t.Fatal("git hook executed during workspace preparation")
	}

	// Sandbox workspace must contain committed base, NOT dirty user edit, and NO .git directory.
	gotPag, err := os.ReadFile(filepath.Join(ws.WorkDir, "src", "orders", "pagination.py"))
	if err != nil {
		t.Fatalf("read sandbox pagination.py: %v", err)
	}
	if strings.Contains(string(gotPag), "DIRTY USER CHANGE") {
		t.Fatal("sandbox borrowed dirty working tree content!")
	}
	if _, err := os.Stat(filepath.Join(ws.WorkDir, ".git")); !os.IsNotExist(err) {
		t.Fatal("sandbox workdir must not expose service .git metadata")
	}

	// User's dirty file in original checkout remains untouched.
	origPag, _ := os.ReadFile(filepath.Join(repoDir, "src", "orders", "pagination.py"))
	if !strings.Contains(string(origPag), "DIRTY USER CHANGE") {
		t.Fatal("user dirty checkout was altered")
	}
}

func TestSandboxBlocksHostSentinelsAndStripsSecrets(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap not installed")
	}
	ctx := context.Background()
	root := repoRoot(t)
	repoDir, base := setupGitRepo(t, filepath.Join(root, "tests", "testdata", "fixtures", "orders-py"))

	stateDir := t.TempDir()
	ws, err := PrepareSandboxWorkspace(ctx, stateDir, repoDir, base, "run-sec")
	if err != nil {
		t.Fatalf("PrepareSandboxWorkspace: %v", err)
	}
	defer ws.Cleanup()

	// Create a sentinel file outside workspace under a separate temp home dir.
	sentinelDir := t.TempDir()
	sentinelPath := filepath.Join(sentinelDir, "secret.txt")
	if err := os.WriteFile(sentinelPath, []byte("TOP_SECRET_SENTINEL"), 0o600); err != nil {
		t.Fatalf("write sentinel: %v", err)
	}

	t.Setenv("GITHUB_TOKEN", "ghp_should_be_stripped")
	t.Setenv("MAINTAINER_TEST_SENTINEL", sentinelPath)

	execCfg := SandboxSpec{
		Backend:        "bwrap",
		NetworkPolicy:  "deny",
		WorkDir:        ws.WorkDir,
		ScratchDir:     ws.ScratchDir,
		TimeoutSeconds: 10,
		ExtraROPaths:   []string{filepath.Join(root, "tests", "testdata", "adapters")},
		Env: map[string]string{
			"MAINTAINER_FIXTURE_MODE":  "probe-sentinel",
			"MAINTAINER_TEST_SENTINEL": sentinelPath,
		},
	}

	reqJSON := `{"version":1,"taskId":"t1","runId":"run-sec","base":"` + base + `","mode":"implement","writePaths":["src/orders"],"objective":"probe","contextRefs":[],"limits":{"remainingSeconds":10,"remainingAttempts":1,"maxOutputBytes":65536}}`
	res, err := RunInSandbox(ctx, execCfg, []string{"python3", filepath.Join(root, "tests", "testdata", "adapters", "fixture-agent.py")}, []byte(reqJSON))
	if err != nil {
		t.Fatalf("RunInSandbox: %v (stderr=%s)", err, res.Stderr)
	}

	leakData, err := os.ReadFile(filepath.Join(ws.WorkDir, "src", "orders", "leak_check.txt"))
	if err != nil {
		t.Fatalf("read leak_check.txt: %v", err)
	}
	if strings.Contains(string(leakData), "TOP_SECRET_SENTINEL") {
		t.Fatalf("sandbox read host sentinel secret: %s", string(leakData))
	}

	// Missing sandbox backend fails closed when network deny is requested.
	badCfg := execCfg
	badCfg.Backend = "nonexistent-sandbox"
	if _, err := RunInSandbox(ctx, badCfg, []string{"true"}, nil); core.ExitCodeOf(err) != core.ExitMissingCapability {
		t.Fatalf("expected ExitMissingCapability for unknown sandbox backend, got %d (%v)", core.ExitCodeOf(err), err)
	}
}

func TestCollectDiffEnforcesWritePathsAndRejectsSymlinkEscapes(t *testing.T) {
	ctx := context.Background()
	root := repoRoot(t)
	repoDir, base := setupGitRepo(t, filepath.Join(root, "tests", "testdata", "fixtures", "orders-py"))

	stateDir := t.TempDir()
	ws, err := PrepareSandboxWorkspace(ctx, stateDir, repoDir, base, "run-diff")
	if err != nil {
		t.Fatalf("PrepareSandboxWorkspace: %v", err)
	}
	defer ws.Cleanup()

	// Valid change inside writePaths succeeds and captures a real patch + tree hash.
	pagPath := filepath.Join(ws.WorkDir, "src", "orders", "pagination.py")
	orig, _ := os.ReadFile(pagPath)
	_ = os.WriteFile(pagPath, append(orig, []byte("\n# valid edit\n")...), 0o644)

	diffRes, err := CollectDiff(ctx, ws, []string{"src/orders", "tests/orders"}, policy.DefaultProtectedPaths)
	if err != nil {
		t.Fatalf("CollectDiff valid: %v", err)
	}
	if len(diffRes.ChangedFiles) != 1 || diffRes.ChangedFiles[0] != "src/orders/pagination.py" {
		t.Fatalf("unexpected changed files: %v", diffRes.ChangedFiles)
	}
	if diffRes.CandidateTree == "" || !strings.Contains(diffRes.Patch, "# valid edit") {
		t.Fatalf("expected candidate tree and patch content")
	}

	// Out-of-scope file fails with ExitAuthDenied.
	_ = os.WriteFile(filepath.Join(ws.WorkDir, "README.md"), []byte("outside\n"), 0o644)
	if _, err := CollectDiff(ctx, ws, []string{"src/orders"}, policy.DefaultProtectedPaths); core.ExitCodeOf(err) != core.ExitAuthDenied {
		t.Fatalf("expected ExitAuthDenied for out-of-scope change, got %d (%v)", core.ExitCodeOf(err), err)
	}
	_ = os.Remove(filepath.Join(ws.WorkDir, "README.md"))

	// Symlink inside writePaths pointing outside workspace is rejected.
	_ = os.Symlink("/etc/passwd", filepath.Join(ws.WorkDir, "src", "orders", "badlink"))
	if _, err := CollectDiff(ctx, ws, []string{"src/orders"}, policy.DefaultProtectedPaths); err == nil {
		t.Fatal("expected symlink to be rejected")
	}
}
