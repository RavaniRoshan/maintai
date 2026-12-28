package workspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
)

// SandboxSpec defines isolation, limits, environment, and mount constraints for one execution.
type SandboxSpec struct {
	Backend        string // "bwrap", "podman", "docker"
	Image          string // required for podman/docker
	NetworkPolicy  string // "deny" (default) or "allow-broker"
	WorkDir        string
	ScratchDir     string
	TimeoutSeconds int
	MaxOutputBytes int
	ExtraROPaths   []string
	Env            map[string]string
}

// SandboxResult holds bounded execution outputs and exit code.
type SandboxResult struct {
	ExitCode int
	Stdout   []byte
	Stderr   string
	TimedOut bool
}

const (
	defaultTimeoutSeconds = 120
	defaultMaxOutputBytes = 2 * 1024 * 1024
)

// RunInSandbox executes argv inside the requested isolation backend without shell interpolation.
func RunInSandbox(ctx context.Context, spec SandboxSpec, argv []string, stdin []byte) (SandboxResult, error) {
	if len(argv) == 0 {
		return SandboxResult{}, core.InvalidInput("empty_command", "sandbox command argv cannot be empty")
	}
	if spec.WorkDir == "" || spec.ScratchDir == "" {
		return SandboxResult{}, core.InvalidInput("missing_workspace_dirs", "WorkDir and ScratchDir are required")
	}
	backend := spec.Backend
	if backend == "" {
		backend = "bwrap"
	}
	netPolicy := spec.NetworkPolicy
	if netPolicy == "" {
		netPolicy = "deny"
	}
	timeout := spec.TimeoutSeconds
	if timeout <= 0 {
		timeout = defaultTimeoutSeconds
	}
	maxOut := spec.MaxOutputBytes
	if maxOut <= 0 {
		maxOut = defaultMaxOutputBytes
	}

	var cmdBin string
	var cmdArgs []string
	var sanitizedEnv []string

	switch backend {
	case "bwrap":
		bwrapPath, err := exec.LookPath("bwrap")
		if err != nil {
			return SandboxResult{}, core.MissingCapability("sandbox_unavailable", "bubblewrap (bwrap) binary is not installed")
		}
		cmdBin = bwrapPath
		cmdArgs, sanitizedEnv = buildBwrapArgs(spec, netPolicy, argv)
	case "podman", "docker":
		rtPath, err := ResolveContainerBinary(backend)
		if err != nil {
			return SandboxResult{}, err
		}
		if spec.Image == "" {
			return SandboxResult{}, core.MissingCapability("sandbox_image_missing", fmt.Sprintf("%s backend requires an image binding", backend))
		}
		cmdBin = rtPath
		cmdArgs, sanitizedEnv = buildContainerArgs(backend, spec, netPolicy, argv)
	default:
		return SandboxResult{}, core.MissingCapability("sandbox_unsupported", fmt.Sprintf("unsupported sandbox backend %q", backend))
	}

	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()

	cmd := exec.Command(cmdBin, cmdArgs...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Env = sanitizedEnv
	if len(stdin) > 0 {
		cmd.Stdin = bytes.NewReader(stdin)
	}

	var stdoutBuf, stderrBuf limitedBuffer
	stdoutBuf.limit = maxOut
	stderrBuf.limit = maxOut
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		return SandboxResult{}, core.WrapBlocked("sandbox_start_failed", fmt.Sprintf("failed to start %s", backend), err)
	}

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	var waitErr error
	timedOut := false
	select {
	case waitErr = <-waitCh:
	case <-runCtx.Done():
		timedOut = errors.Is(runCtx.Err(), context.DeadlineExceeded)
		if cmd.Process != nil {
			// Terminate the entire process group cleanly.
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		waitErr = <-waitCh
	}

	res := SandboxResult{
		Stdout:   stdoutBuf.Bytes(),
		Stderr:   core.Redact(stderrBuf.String()),
		TimedOut: timedOut,
	}
	if waitErr == nil {
		res.ExitCode = 0
		return res, nil
	}

	if timedOut {
		res.ExitCode = -1
		return res, core.ResourceLimit("execution_timeout", fmt.Sprintf("sandboxed execution exceeded %d seconds", timeout))
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		res.ExitCode = -1
		return res, core.Blocked("execution_cancelled", "execution cancelled")
	}

	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
		return res, core.WrapBlocked("sandbox_nonzero_exit", fmt.Sprintf("sandbox process exited with code %d", res.ExitCode), waitErr)
	}
	res.ExitCode = -1
	return res, core.WrapBlocked("sandbox_wait_failed", "sandbox process failed", waitErr)
}

func buildBwrapArgs(spec SandboxSpec, netPolicy string, argv []string) ([]string, []string) {
	sandboxHome := filepath.Join(spec.ScratchDir, "home")
	_ = os.MkdirAll(sandboxHome, 0o700)

	args := []string{}
	addSystemPath := func(p string) {
		info, err := os.Lstat(p)
		if err != nil {
			return
		}
		if info.Mode()&os.ModeSymlink != 0 {
			if target, err := os.Readlink(p); err == nil {
				args = append(args, "--symlink", target, p)
			}
			return
		}
		args = append(args, "--ro-bind", p, p)
	}

	addSystemPath("/usr")
	addSystemPath("/bin")
	addSystemPath("/sbin")
	addSystemPath("/lib")
	addSystemPath("/lib64")
	for _, etcItem := range []string{"/etc/alternatives", "/etc/ld.so.cache", "/etc/ssl", "/etc/resolv.conf", "/etc/nsswitch.conf", "/etc/passwd", "/etc/group"} {
		if _, err := os.Lstat(etcItem); err == nil {
			args = append(args, "--ro-bind", etcItem, etcItem)
		}
	}

	args = append(args,
		"--dev", "/dev",
		"--proc", "/proc",
		"--tmpfs", "/tmp",
		"--tmpfs", "/run",
		"--tmpfs", "/home",
	)

	// Bind user-local toolchains read-only (only specific toolchain dirs, never personal home data) if present.
	var pythonUserBase string
	seenRO := make(map[string]struct{})
	bindROOnce := func(p string) {
		if p == "" {
			return
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			return
		}
		if _, ok := seenRO[abs]; ok {
			return
		}
		if _, err := os.Stat(abs); err == nil {
			seenRO[abs] = struct{}{}
			args = append(args, "--ro-bind", abs, abs)
		}
	}
	hostHome, _ := os.UserHomeDir()
	if hostHome != "" {
		localBase := filepath.Join(hostHome, ".local")
		for _, sub := range []string{"bin", "lib"} {
			p := filepath.Join(localBase, sub)
			if _, err := os.Stat(p); err == nil {
				bindROOnce(p)
				pythonUserBase = localBase
			}
		}
	}
	goRoot := hostGoRoot()
	for _, tp := range toolchainROPaths(os.Getenv("PATH"), hostHome, goRoot) {
		bindROOnce(tp)
	}
	bindROOnce("/home/linuxbrew")

	for _, ro := range spec.ExtraROPaths {
		bindROOnce(ro)
	}

	args = append(args,
		"--bind", sandboxHome, "/sandbox-home",
		"--bind", spec.WorkDir, spec.WorkDir,
		"--chdir", spec.WorkDir,
	)

	if netPolicy == "deny" {
		args = append(args, "--unshare-net")
	}
	args = append(args, "--unshare-pid", "--die-with-parent")

	envMap := sanitizedEnvMap(spec.Env, "/sandbox-home", pythonUserBase)
	for k, v := range envMap {
		args = append(args, "--setenv", k, v)
	}
	args = append(args, "--")
	args = append(args, argv...)

	return args, []string{"PATH=" + envMap["PATH"]}
}

func buildContainerArgs(backend string, spec SandboxSpec, netPolicy string, argv []string) ([]string, []string) {
	sandboxHome := filepath.Join(spec.ScratchDir, "home")
	_ = os.MkdirAll(sandboxHome, 0o700)

	args := []string{
		"run", "--rm", "-i",
		"--cap-drop=ALL",
		"--security-opt=no-new-privileges",
		"--read-only",
		"--pids-limit=128",
		"--memory=1024m",
		"--cpus=1",
		"--tmpfs", "/tmp:rw,noexec,nosuid,size=128m",
		"-v", sandboxHome + ":/sandbox-home:rw",
		"--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
	}
	if backend == "podman" {
		args = append(args, "--userns=keep-id")
	}
	args = append(args,
		"-v", spec.WorkDir+":/work:rw",
		"-w", "/work",
	)
	if netPolicy == "deny" {
		args = append(args, "--network=none")
	} else if netPolicy == "allow-broker" && backend == "docker" {
		args = append(args, "--add-host=host.docker.internal:host-gateway")
	}
	for _, ro := range spec.ExtraROPaths {
		if ro != "" {
			if abs, err := filepath.Abs(ro); err == nil {
				args = append(args, "-v", abs+":"+abs+":ro")
			}
		}
	}
	envMap := sanitizedEnvMap(spec.Env, "/sandbox-home", "")
	for k, v := range envMap {
		if k == "PATH" {
			continue
		}
		args = append(args, "-e", k+"="+v)
	}
	args = append(args, spec.Image)
	args = append(args, argv...)
	return args, os.Environ()
}

func hostGoRoot() string {
	if gr := strings.TrimSpace(os.Getenv("GOROOT")); gr != "" {
		return gr
	}
	if goBin, err := exec.LookPath("go"); err == nil {
		if resolved, rErr := filepath.EvalSymlinks(goBin); rErr == nil {
			goBin = resolved
		}
		// Resolved .../bin/go -> parent is bin, grandparent is GOROOT.
		root := filepath.Dir(filepath.Dir(goBin))
		if root != "/" && root != "." {
			return root
		}
	}
	return ""
}

func toolchainROPaths(pathEnv, hostHome, goRoot string) []string {
	var paths []string
	seen := make(map[string]struct{})
	add := func(p string) {
		p = filepath.Clean(strings.TrimSpace(p))
		if p == "" || p == "/" || p == "." {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		paths = append(paths, p)
	}

	for _, entry := range filepath.SplitList(pathEnv) {
		clean := filepath.Clean(entry)
		if hostHome != "" && strings.HasPrefix(clean, filepath.Clean(hostHome)+string(filepath.Separator)) {
			rel, _ := filepath.Rel(hostHome, clean)
			if strings.HasPrefix(rel, ".nvm/") || strings.HasPrefix(rel, ".volta/") || strings.HasPrefix(rel, ".asdf/") || strings.HasPrefix(rel, "go/") || rel == "go" || strings.HasPrefix(rel, "go-sdk/") {
				dir := filepath.Dir(clean)
				if dir != filepath.Clean(hostHome) {
					add(dir)
				}
			}
		}
		// Allow managed toolchains installed under /opt/* (e.g. GitHub Actions /opt/hostedtoolcache/go/.../x64/bin).
		if strings.HasPrefix(clean, "/opt/") {
			parent := filepath.Dir(clean)
			if parent != "/opt" {
				add(parent)
			}
		}
	}

	if goRoot != "" {
		gr := filepath.Clean(goRoot)
		if !strings.HasPrefix(gr, "/usr/") && gr != "/usr" && !strings.HasPrefix(gr, "/bin/") && !strings.HasPrefix(gr, "/lib/") {
			add(gr)
			if resolved, err := filepath.EvalSymlinks(gr); err == nil && resolved != "" {
				resClean := filepath.Clean(resolved)
				if !strings.HasPrefix(resClean, "/usr/") && resClean != "/usr" {
					add(resClean)
				}
			}
		}
	}
	return paths
}

// sanitizedEnvMap builds a minimal deterministic environment for sandboxes.
func sanitizedEnvMap(extra map[string]string, homeDir, pythonUserBase string) map[string]string {
	pathVal := "/usr/local/bin:/usr/bin:/bin"
	if p := os.Getenv("PATH"); p != "" {
		pathVal = p
	}
	out := map[string]string{
		"PATH":                    pathVal,
		"HOME":                    homeDir,
		"TMPDIR":                  "/tmp",
		"LANG":                    "C.UTF-8",
		"LC_ALL":                  "C.UTF-8",
		"TZ":                      "UTC",
		"PYTHONDONTWRITEBYTECODE": "1",
		"NO_COLOR":                "1",
	}
	if pythonUserBase != "" {
		out["PYTHONUSERBASE"] = pythonUserBase
	}
	for k, v := range extra {
		if k == "" || k == "HOME" || k == "LD_PRELOAD" || k == "LD_LIBRARY_PATH" || strings.HasPrefix(k, "BASH_FUNC_") {
			continue
		}
		out[k] = v
	}
	return out
}

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.limit <= 0 {
		return l.buf.Write(p)
	}
	rem := l.limit - l.buf.Len()
	if rem > 0 {
		take := len(p)
		if take > rem {
			take = rem
		}
		_, _ = l.buf.Write(p[:take])
	}
	return len(p), nil
}

func (l *limitedBuffer) Bytes() []byte {
	return l.buf.Bytes()
}

func (l *limitedBuffer) String() string {
	return l.buf.String()
}

var _ io.Writer = (*limitedBuffer)(nil)

// ExtraROPathsForCommand returns existing non-system host parent directories for executable/script args
// so operator-bound tools outside /usr or /bin can be bind-mounted read-only into bwrap/podman sandboxes.
func ExtraROPathsForCommand(argv []string) []string {
	var out []string
	seen := map[string]struct{}{}
	addOneDir := func(candidate string) {
		if candidate == "" || !filepath.IsAbs(candidate) {
			return
		}
		if _, err := os.Stat(candidate); err != nil {
			return
		}
		dir := filepath.Clean(filepath.Dir(candidate))
		if dir == "/" || dir == "/usr" || strings.HasPrefix(dir, "/usr/") || dir == "/bin" || dir == "/sbin" {
			return
		}
		if _, ok := seen[dir]; !ok {
			seen[dir] = struct{}{}
			out = append(out, dir)
		}
	}
	addDir := func(candidate string) {
		addOneDir(candidate)
		if candidate == "" || !filepath.IsAbs(candidate) {
			return
		}
		cur := candidate
		for hops := 0; hops < 16; hops++ {
			target, err := os.Readlink(cur)
			if err != nil {
				break
			}
			if !filepath.IsAbs(target) {
				target = filepath.Join(filepath.Dir(cur), target)
			}
			target = filepath.Clean(target)
			addOneDir(target)
			cur = target
		}
		if resolved, err := filepath.EvalSymlinks(candidate); err == nil && resolved != candidate {
			addOneDir(resolved)
		}
	}
	if len(argv) > 0 {
		addDir(argv[0])
	}
	if len(argv) > 1 && strings.HasSuffix(argv[1], ".py") {
		addDir(argv[1])
	}
	return out
}

// ResolveContainerBinary locates a runnable container CLI ("podman" or "docker"), skipping dead wrapper shims
// earlier on PATH when a healthy runtime binary (e.g. /usr/bin/docker) exists on the host.
func ResolveContainerBinary(backend string) (string, error) {
	if backend != "docker" {
		p, err := exec.LookPath(backend)
		if err != nil {
			return "", core.MissingCapability("sandbox_unavailable", fmt.Sprintf("%s binary is not installed", backend))
		}
		return p, nil
	}

	var candidates []string
	seen := map[string]struct{}{}
	add := func(p string) {
		if p == "" {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		candidates = append(candidates, p)
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		add(filepath.Join(dir, "docker"))
	}
	add("/usr/bin/docker")
	add("/usr/local/bin/docker")

	for _, cand := range candidates {
		info, err := os.Stat(cand)
		if err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
			continue
		}
		out, err := exec.Command(cand, "--version").CombinedOutput()
		if err == nil && strings.Contains(string(out), "Docker version") {
			return cand, nil
		}
	}
	if p, err := exec.LookPath("docker"); err == nil {
		// Fallback to executing candidate cleanly even if it's a wrapper when no official Docker Desktop CLI exists.
		if out, verErr := exec.Command(p, "--version").CombinedOutput(); verErr == nil && len(out) > 0 {
			return p, nil
		}
	}
	return "", core.MissingCapability("sandbox_unavailable", "working docker binary is not installed")
}
