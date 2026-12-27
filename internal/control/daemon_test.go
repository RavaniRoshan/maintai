package control

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/runtime"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func setupOrdersCheckout(t *testing.T) string {
	t.Helper()
	src := filepath.Join(repoRoot(t), "tests", "testdata", "fixtures", "orders-py")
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

func writeControlInst(t *testing.T, homeDir string) {
	t.Helper()
	adapterPath := filepath.Join(repoRoot(t), "tests", "testdata", "adapters", "fixture-agent.py")
	cfg := `version: 1
engines:
  local-worker:
    adapterType: executable
    command: ["python3", "` + adapterPath + `"]
    sandbox: bwrap
    networkPolicy: deny
    modelDestination: local-only
    env:
      MAINTAINER_FIXTURE_MODE: "fix-orders"
checks:
  unit-tests:
    argv: ["pytest"]
    workdir: "."
    timeout: 60
    kind: pytest
allowedWritePaths:
  - src/orders
  - tests/orders
`
	_ = os.MkdirAll(homeDir, 0o700)
	_ = os.WriteFile(filepath.Join(homeDir, "installation.yaml"), []byte(cfg), 0o600)
}

func TestDaemonUnixSocketAsyncTaskIdempotencyAndControlsT13(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap unavailable")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	homeDir := filepath.Join(t.TempDir(), "home")
	t.Setenv("MAINTAINER_HOME", homeDir)
	writeControlInst(t, homeDir)
	repoDir := setupOrdersCheckout(t)

	svc, err := runtime.NewService(ctx, homeDir, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	srv, err := StartDaemonServer(ctx, svc)
	if err != nil {
		t.Fatalf("StartDaemonServer: %v", err)
	}
	defer srv.Shutdown(context.Background())

	// Socket permissions must be owner-only (0600).
	info, err := os.Stat(srv.SocketPath())
	if err != nil {
		t.Fatalf("stat socket: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected socket mode 0600, got %o", info.Mode().Perm())
	}

	client := NewSocketClient(srv.SocketPath())

	// 1. Health check via Unix socket.
	var health runtime.HealthStatus
	if status, err := client.DoJSON(ctx, http.MethodGet, "/v1/health", "", nil, &health); err != nil || status != 200 || !health.Live {
		t.Fatalf("GET /v1/health: status=%d health=%+v err=%v", status, health, err)
	}

	// 2. Async task submission returns 202 and runs even after client request closes (T13).
	issuePath := filepath.Join(repoRoot(t), "tests", "testdata", "issues", "issue-142.md")
	taskReq := map[string]any{
		"repoRoot": repoDir,
		"filePath": issuePath,
		"async":    true,
	}
	var accepted struct {
		TaskID string `json:"taskId"`
		State  string `json:"state"`
	}
	status, err := client.DoJSON(ctx, http.MethodPost, "/v1/tasks", "idem-task-1", taskReq, &accepted)
	if err != nil || status != http.StatusAccepted || accepted.TaskID == "" {
		t.Fatalf("POST /v1/tasks: status=%d accepted=%+v err=%v", status, accepted, err)
	}

	// 3. Replaying same idempotency key + payload returns cached 202; differing payload returns 409 Conflict (§25).
	var replayed struct {
		TaskID string `json:"taskId"`
	}
	if st2, err := client.DoJSON(ctx, http.MethodPost, "/v1/tasks", "idem-task-1", taskReq, &replayed); err != nil || st2 != http.StatusAccepted || replayed.TaskID != accepted.TaskID {
		t.Fatalf("expected idempotent replay, got st=%d task=%+v err=%v", st2, replayed, err)
	}
	conflictReq := map[string]any{"repoRoot": repoDir, "localText": "different payload", "async": true}
	if stConf, _ := client.DoJSON(ctx, http.MethodPost, "/v1/tasks", "idem-task-1", conflictReq, nil); stConf != http.StatusConflict {
		t.Fatalf("expected 409 Conflict for mismatched payload under same idempotency key, got %d", stConf)
	}

	// 4. Poll GET /v1/tasks/{id} until daemon finishes V3 verification cleanly.
	deadline := time.Now().Add(15 * time.Second)
	var detail TaskDetailResponse
	for time.Now().Before(deadline) {
		st, err := client.DoJSON(ctx, http.MethodGet, "/v1/tasks/"+accepted.TaskID, "", nil, &detail)
		if err == nil && st == 200 && detail.Task.State == core.TaskTerminal {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if detail.Task.State != core.TaskTerminal || detail.Evidence == nil || detail.Evidence.Grade != core.GradeV3 {
		t.Fatalf("expected daemon async task to reach terminal V3, got %+v", detail)
	}

	// 5. CLI pause --all and resume --all route over socket cleanly.
	var out, errBuf bytes.Buffer
	if code := RunCLI(ctx, []string{"pause", "--all", "--reason", "drill", "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("CLI pause --all failed code=%d out=%s err=%s", code, out.String(), errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := RunCLI(ctx, []string{"resume", "--all", "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("CLI resume --all failed code=%d out=%s err=%s", code, out.String(), errBuf.String())
	}

	// 6. Backup create & restore CLI commands work cleanly.
	backupDir := filepath.Join(t.TempDir(), "backup")
	restoredHome := filepath.Join(t.TempDir(), "restored-home")
	out.Reset()
	errBuf.Reset()
	if code := RunCLI(ctx, []string{"backup", "create", "--out", backupDir, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("backup create failed code=%d out=%s err=%s", code, out.String(), errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := RunCLI(ctx, []string{"backup", "restore", "--from", backupDir, "--home", restoredHome, "--json"}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), `"pausedAll": true`) {
		t.Fatalf("backup restore failed code=%d out=%s err=%s", code, out.String(), errBuf.String())
	}
}

func TestDaemonBackgroundScheduleTickerRunsAndStopsCleanly(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	homeDir := filepath.Join(t.TempDir(), "home")
	repoDir := setupOrdersCheckout(t)
	mDir := filepath.Join(repoDir, ".maintainer")
	_ = os.MkdirAll(mDir, 0o755)
	_ = os.WriteFile(filepath.Join(mDir, "maintainer.yaml"), []byte(`apiVersion: maintainer/v1
kind: Maintainer
metadata:
  name: orders
spec:
  mode: daemon
  source: github
  agents:
    - name: orders
      engine: local-worker
      instructions: Repair order pagination with regression tests.
      writePaths: [src/orders, tests/orders]
      triggers: [manual, schedule]
      scheduleUTC: "*/5 * * * *"
      authorization: trusted
      checks: [unit-tests]
      limits:
        taskSeconds: 900
        maxAttempts: 2
        maxRevisions: 5
        maxParallel: 1
  verification:
    readyMinimum: V3
    allowDraft: true
  memory:
    observations: scoped
    skills: approved
`), 0o644)
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@e", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@e")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("add", ".maintainer/maintainer.yaml")
	git("commit", "-m", "schedule")

	writeControlInst(t, homeDir)
	svc, err := runtime.NewService(ctx, homeDir, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	applyRes, err := svc.Apply(ctx, repoDir, "")
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	schedsBefore, _ := svc.Store().ListSchedules(ctx, applyRes.RepoID)
	if len(schedsBefore) != 1 {
		t.Fatalf("expected 1 registered schedule, got %+v", schedsBefore)
	}
	past := time.Now().UTC().Add(-20 * time.Minute)
	schedsBefore[0].LastRunAt = past.Format(time.RFC3339Nano)
	schedsBefore[0].NextRunAt = past.Add(5 * time.Minute).Format(time.RFC3339Nano)
	if err := svc.Store().UpsertSchedule(ctx, schedsBefore[0]); err != nil {
		t.Fatalf("UpsertSchedule: %v", err)
	}

	srv, err := StartDaemonServerWithOptions(ctx, svc, DaemonOptions{TickInterval: 20 * time.Millisecond})
	if err != nil {
		t.Fatalf("StartDaemonServerWithOptions: %v", err)
	}
	defer srv.Shutdown(context.Background())

	deadline := time.Now().Add(3 * time.Second)
	triggered := false
	for time.Now().Before(deadline) {
		scheds, err := svc.Store().ListSchedules(ctx, applyRes.RepoID)
		if err == nil && len(scheds) == 1 && scheds[0].LastRunAt != schedsBefore[0].LastRunAt {
			triggered = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !triggered {
		scheds, _ := svc.Store().ListSchedules(ctx, applyRes.RepoID)
		t.Fatalf("expected daemon background ticker to run due schedule, got %+v", scheds)
	}
}
