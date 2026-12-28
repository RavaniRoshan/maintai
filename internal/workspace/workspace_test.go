package workspace

import (
	"archive/tar"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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

func TestCollectDiffRejectsCaseCollidingPaths(t *testing.T) {
	ctx := context.Background()
	root := repoRoot(t)
	repoDir, base := setupGitRepo(t, filepath.Join(root, "tests", "testdata", "fixtures", "orders-py"))
	stateDir := t.TempDir()

	// 1. Two new files in candidate workspace whose paths collide case-insensitively.
	ws1, err := PrepareSandboxWorkspace(ctx, stateDir, repoDir, base, "run-case-1")
	if err != nil {
		t.Fatalf("PrepareSandboxWorkspace 1: %v", err)
	}
	defer ws1.Cleanup()
	_ = os.WriteFile(filepath.Join(ws1.WorkDir, "src", "orders", "Tax.py"), []byte("x=1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(ws1.WorkDir, "src", "orders", "tax.py"), []byte("x=2\n"), 0o644)
	if _, err := CollectDiff(ctx, ws1, []string{"src/orders"}, policy.DefaultProtectedPaths); core.ExitCodeOf(err) != core.ExitInvalidInput {
		t.Fatalf("expected ExitInvalidInput for case-colliding candidate files, got %d (%v)", core.ExitCodeOf(err), err)
	}

	// 2. Single new file colliding case-insensitively with existing base file `src/orders/pagination.py`.
	ws2, err := PrepareSandboxWorkspace(ctx, stateDir, repoDir, base, "run-case-2")
	if err != nil {
		t.Fatalf("PrepareSandboxWorkspace 2: %v", err)
	}
	defer ws2.Cleanup()
	_ = os.WriteFile(filepath.Join(ws2.WorkDir, "src", "orders", "Pagination.py"), []byte("shadow\n"), 0o644)
	if _, err := CollectDiff(ctx, ws2, []string{"src/orders"}, policy.DefaultProtectedPaths); core.ExitCodeOf(err) != core.ExitInvalidInput {
		t.Fatalf("expected ExitInvalidInput for base-tree case collision, got %d (%v)", core.ExitCodeOf(err), err)
	}
}

func TestBuildContainerArgsPodmanAndDocker(t *testing.T) {
	scratch := t.TempDir()
	work := t.TempDir()
	spec := SandboxSpec{
		Image:         "localhost/maintai:test",
		NetworkPolicy: "deny",
		WorkDir:       work,
		ScratchDir:    scratch,
	}

	pArgs, _ := buildContainerArgs("podman", spec, "deny", []string{"/bin/probe"})
	if !slices.Contains(pArgs, "--userns=keep-id") {
		t.Fatalf("expected podman args to contain --userns=keep-id, got %v", pArgs)
	}
	expectedHomeBind := filepath.Join(scratch, "home") + ":/sandbox-home:rw"
	if !slices.Contains(pArgs, expectedHomeBind) {
		t.Fatalf("expected %q bind mount for host verifier artifact retrieval, got %v", expectedHomeBind, pArgs)
	}

	dArgs, _ := buildContainerArgs("docker", spec, "deny", []string{"/bin/probe"})
	if slices.Contains(dArgs, "--userns=keep-id") {
		t.Fatalf("docker args must not contain podman-only --userns=keep-id: %v", dArgs)
	}
	if !slices.Contains(dArgs, expectedHomeBind) {
		t.Fatalf("expected docker args to bind mount %q, got %v", expectedHomeBind, dArgs)
	}
}

func TestPodmanRootlessSandboxOffline(t *testing.T) {
	if _, err := exec.LookPath("podman"); err != nil {
		t.Skip("podman unavailable")
	}
	ctx := context.Background()
	tmp := t.TempDir()

	// Build a minimal static probe executable (no network image pulls needed!).
	probeSrc := filepath.Join(tmp, "probe.go")
	probeBin := filepath.Join(tmp, "probe")
	code := `package main
import (
	"fmt"
	"net/http"
	"os"
	"time"
)
func main() {
	if err := os.WriteFile("/work/podman_out.txt", []byte("written"), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write work: %v\n", err)
		os.Exit(2)
	}
	if err := os.WriteFile("/sandbox-home/junit-unit.xml", []byte("<testsuite/>"), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write sandbox-home: %v\n", err)
		os.Exit(3)
	}
	if _, err := os.ReadFile(os.Getenv("SENTINEL_PATH")); err == nil {
		fmt.Fprintf(os.Stderr, "read sentinel unexpectedly\n")
		os.Exit(4)
	}
	c := &http.Client{Timeout: 500 * time.Millisecond}
	if _, err := c.Get(os.Getenv("EGRESS_URL")); err == nil {
		fmt.Fprintf(os.Stderr, "egress succeeded unexpectedly\n")
		os.Exit(5)
	}
	fmt.Println("PODMAN_PROBE_OK")
}
`
	if err := os.WriteFile(probeSrc, []byte(code), 0o644); err != nil {
		t.Fatalf("write probe.go: %v", err)
	}
	buildCmd := exec.CommandContext(ctx, "go", "build", "-o", probeBin, probeSrc)
	buildCmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("compile static probe: %v\n%s", err, out)
	}

	tarPath := filepath.Join(tmp, "rootfs.tar")
	tfFile, err := os.Create(tarPath)
	if err != nil {
		t.Fatalf("create tar: %v", err)
	}
	tw := tar.NewWriter(tfFile)
	binBytes, _ := os.ReadFile(probeBin)
	_ = tw.WriteHeader(&tar.Header{Name: "bin/probe", Mode: 0o755, Size: int64(len(binBytes))})
	_, _ = tw.Write(binBytes)
	for _, d := range []string{"work", "tmp", "sandbox-home"} {
		_ = tw.WriteHeader(&tar.Header{Name: d, Typeflag: tar.TypeDir, Mode: 0o755})
	}
	_ = tw.Close()
	_ = tfFile.Close()

	imageTag := fmt.Sprintf("localhost/maintai-podman-qual:%d", time.Now().UnixNano())
	imp := exec.CommandContext(ctx, "podman", "import", tarPath, imageTag)
	if out, err := imp.CombinedOutput(); err != nil {
		t.Skipf("rootless podman import unavailable on this host (%v): %s", err, out)
	}
	defer func() {
		_ = exec.Command("podman", "rmi", "-f", imageTag).Run()
	}()

	var hit atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit.Store(true)
		w.WriteHeader(200)
	}))
	defer srv.Close()

	sentinel := filepath.Join(tmp, "host-secret.txt")
	_ = os.WriteFile(sentinel, []byte("HOST_SECRET"), 0o600)

	workDir := filepath.Join(tmp, "work")
	scratchDir := filepath.Join(tmp, "scratch")
	_ = os.MkdirAll(workDir, 0o755)
	_ = os.MkdirAll(filepath.Join(scratchDir, "home"), 0o700)

	res, err := RunInSandbox(ctx, SandboxSpec{
		Backend:        "podman",
		Image:          imageTag,
		NetworkPolicy:  "deny",
		WorkDir:        workDir,
		ScratchDir:     scratchDir,
		TimeoutSeconds: 20,
		Env: map[string]string{
			"SENTINEL_PATH": sentinel,
			"EGRESS_URL":    srv.URL,
		},
	}, []string{"/bin/probe"}, nil)
	if err != nil {
		t.Fatalf("RunInSandbox podman failed: %v (stderr=%s stdout=%s)", err, res.Stderr, string(res.Stdout))
	}
	if hit.Load() || !strings.Contains(string(res.Stdout), "PODMAN_PROBE_OK") {
		t.Fatalf("unexpected podman probe output/egress hit=%v stdout=%q", hit.Load(), string(res.Stdout))
	}
	if b, err := os.ReadFile(filepath.Join(workDir, "podman_out.txt")); err != nil || string(b) != "written" {
		t.Fatalf("expected /work/podman_out.txt writable by container UID, got %q err=%v", string(b), err)
	}
	if b, err := os.ReadFile(filepath.Join(scratchDir, "home", "junit-unit.xml")); err != nil || string(b) != "<testsuite/>" {
		t.Fatalf("expected /sandbox-home/junit-unit.xml readable on host, got %q err=%v", string(b), err)
	}
}

func TestMaterializeDisposableGitAndApplyPatch(t *testing.T) {
	ctx := context.Background()
	root := repoRoot(t)
	repoDir, base := setupGitRepo(t, filepath.Join(root, "tests", "testdata", "fixtures", "orders-py"))
	ws, err := PrepareSandboxWorkspace(ctx, t.TempDir(), repoDir, base, "run-gitpatch")
	if err != nil {
		t.Fatalf("PrepareSandboxWorkspace: %v", err)
	}
	defer ws.Cleanup()

	if err := ws.MaterializeDisposableGit(ctx); err != nil {
		t.Fatalf("MaterializeDisposableGit: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws.WorkDir, ".git")); err != nil {
		t.Fatalf("expected disposable .git in WorkDir: %v", err)
	}

	// Edit a file inside a second workspace to capture a real unified diff, then ApplyPatch on ws.
	wsPatch, err := PrepareSandboxWorkspace(ctx, t.TempDir(), repoDir, base, "run-srcpatch")
	if err != nil {
		t.Fatalf("PrepareSandboxWorkspace 2: %v", err)
	}
	defer wsPatch.Cleanup()
	_ = os.WriteFile(filepath.Join(wsPatch.WorkDir, "src", "orders", "applied.txt"), []byte("hello patch\n"), 0o644)
	diffRes, err := CollectDiff(ctx, wsPatch, []string{"src/orders"}, policy.DefaultProtectedPaths)
	if err != nil {
		t.Fatalf("CollectDiff: %v", err)
	}

	if err := ws.ApplyPatch(ctx, diffRes.Patch); err != nil {
		t.Fatalf("ApplyPatch valid: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(ws.WorkDir, "src", "orders", "applied.txt")); err != nil || string(b) != "hello patch\n" {
		t.Fatalf("expected patched file in WorkDir, got %q err=%v", string(b), err)
	}
	if err := ws.ApplyPatch(ctx, "not a valid unified diff\n"); core.ExitCodeOf(err) != core.ExitBlocked {
		t.Fatalf("expected ExitBlocked on corrupt patch, got %d (%v)", core.ExitCodeOf(err), err)
	}
}

func TestExtraROPathsForCommand(t *testing.T) {
	tmp := t.TempDir()
	worker := filepath.Join(tmp, "worker-bin")
	script := filepath.Join(tmp, "sub", "agent.py")
	_ = os.MkdirAll(filepath.Dir(script), 0o755)
	_ = os.WriteFile(worker, []byte("x"), 0o755)
	_ = os.WriteFile(script, []byte("x"), 0o644)

	ro := ExtraROPathsForCommand([]string{worker, script})
	if len(ro) != 2 || ro[0] != tmp || ro[1] != filepath.Dir(script) {
		t.Fatalf("unexpected ExtraROPathsForCommand: %v", ro)
	}
	if sysRO := ExtraROPathsForCommand([]string{"/usr/bin/python3"}); len(sysRO) != 0 {
		t.Fatalf("expected /usr/bin omitted from extra RO paths, got %v", sysRO)
	}
}

func TestExtraROPathsForCommandResolvesSymlinkChain(t *testing.T) {
	tmp := t.TempDir()
	realDir := filepath.Join(tmp, "pkg", "releases", "1.0", "bin")
	_ = os.MkdirAll(realDir, 0o755)
	realBin := filepath.Join(realDir, "tool")
	_ = os.WriteFile(realBin, []byte("#!/bin/sh\necho SYMLINK_OK\n"), 0o755)

	currentDir := filepath.Join(tmp, "pkg", "current")
	_ = os.Symlink(filepath.Join(tmp, "pkg", "releases", "1.0"), currentDir)

	binDir := filepath.Join(tmp, "bin")
	_ = os.MkdirAll(binDir, 0o755)
	shim := filepath.Join(binDir, "tool")
	_ = os.Symlink(filepath.Join(currentDir, "bin", "tool"), shim)

	ro := ExtraROPathsForCommand([]string{shim})
	if !slices.Contains(ro, binDir) || !slices.Contains(ro, realDir) || !slices.Contains(ro, filepath.Join(currentDir, "bin")) {
		t.Fatalf("expected symlink dir, intermediate link dir, and resolved dir in ExtraROPathsForCommand, got %v", ro)
	}

	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap not available")
	}
	workDir := filepath.Join(tmp, "work")
	scratchDir := filepath.Join(tmp, "scratch")
	_ = os.MkdirAll(workDir, 0o755)
	_ = os.MkdirAll(filepath.Join(scratchDir, "home"), 0o700)
	res, err := RunInSandbox(context.Background(), SandboxSpec{
		Backend:        "bwrap",
		NetworkPolicy:  "deny",
		WorkDir:        workDir,
		ScratchDir:     scratchDir,
		ExtraROPaths:   ro,
		TimeoutSeconds: 10,
	}, []string{shim}, nil)
	if err != nil || strings.TrimSpace(string(res.Stdout)) != "SYMLINK_OK" {
		t.Fatalf("expected symlinked command to execute in bwrap, got err=%v stdout=%q stderr=%q", err, string(res.Stdout), res.Stderr)
	}
}

func TestResolveContainerBinarySkipsBrokenShim(t *testing.T) {
	fakeDir := t.TempDir()
	brokenDocker := filepath.Join(fakeDir, "docker")
	_ = os.WriteFile(brokenDocker, []byte("#!/bin/sh\nexit 127\n"), 0o755)

	origPath := os.Getenv("PATH")
	t.Setenv("PATH", fakeDir+":"+origPath)
	resolved, err := ResolveContainerBinary("docker")
	if _, statErr := os.Stat("/usr/bin/docker"); statErr == nil {
		if err != nil || resolved != "/usr/bin/docker" {
			t.Fatalf("expected ResolveContainerBinary to skip broken shim and find /usr/bin/docker, got %q err=%v", resolved, err)
		}
	}
}

func TestWriteTextCandidateChecksEntireEditScopeBeforeWriting(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "src"), 0700); err != nil {
		t.Fatal(err)
	}
	ws := SandboxWorkspace{WorkDir: dir}
	err := ws.WriteTextCandidate(map[string]string{"src/allowed.txt": "test", "outside.txt": "denied"}, []string{"src"}, policy.DefaultProtectedPaths)
	if err == nil {
		t.Fatal("accepted a file outside the effective write paths")
	}
	if _, err := os.Stat(filepath.Join(dir, "src", "allowed.txt")); !os.IsNotExist(err) {
		t.Fatalf("partial edit was written: %v", err)
	}
}

func TestToolchainROPathsForOptHostedToolcacheAndCustomGoRoot(t *testing.T) {
	paths := toolchainROPaths(
		"/opt/hostedtoolcache/go/1.27.2/x64/bin:/opt/hostedtoolcache/node/24.1.0/x64/bin:/home/runner/.nvm/versions/node/v24/bin:/usr/bin",
		"/home/runner",
		"/opt/hostedtoolcache/go/1.27.2/x64",
	)
	want := map[string]bool{
		"/opt/hostedtoolcache/go/1.27.2/x64":   false,
		"/opt/hostedtoolcache/node/24.1.0/x64": false,
		"/home/runner/.nvm/versions/node/v24":  false,
	}
	for _, p := range paths {
		if _, ok := want[p]; ok {
			want[p] = true
		}
		if p == "/opt" || p == "/home/runner" || p == "/usr" {
			t.Fatalf("unexpected broad root bind path %q in %v", p, paths)
		}
	}
	for k, seen := range want {
		if !seen {
			t.Fatalf("expected toolchain path %q in %v", k, paths)
		}
	}
}
