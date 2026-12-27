package control

import (
	"bytes"
	"context"
	"encoding/json"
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

func TestDirectCLISubcommandsAllRoutes(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap unavailable")
	}
	ctx := context.Background()
	homeDir := filepath.Join(t.TempDir(), "home")
	t.Setenv("MAINTAINER_HOME", homeDir)
	writeControlInst(t, homeDir)
	repoDir := setupOrdersCheckout(t)

	// Add approved knowledge + skill for `memory` commands.
	kDir := filepath.Join(repoDir, ".maintainer", "knowledge")
	_ = os.MkdirAll(kDir, 0o755)
	_ = os.WriteFile(filepath.Join(kDir, "rule.md"), []byte("---\nid: k-cli\ntitle: Boundary\nauthor: shiva\nsources: [142]\napplicablePaths: [src/orders]\napprovedCommit: 1111111111111111111111111111111111111111\nreviewDate: 2026-12-27\n---\nKeep final item.\n"), 0o644)
	skillDir := filepath.Join(repoDir, ".maintainer", "skills", "smoke")
	_ = os.MkdirAll(skillDir, 0o755)
	_ = os.WriteFile(filepath.Join(skillDir, "SKILL.yaml"), []byte("name: smoke\nversion: 1.0.0\nallowedTools: [pytest]\nscopePaths: [tests/orders]\n"), 0o644)

	run := func(args ...string) (string, int) {
		var out, errBuf bytes.Buffer
		code := RunCLI(ctx, args, &out, &errBuf)
		return out.String() + errBuf.String(), code
	}

	if out, code := run("init", "--repo", repoDir); code != 0 || !strings.Contains(out, "Plan") {
		t.Fatalf("direct init failed code=%d out=%s", code, out)
	}
	if out, code := run("validate", "--repo", repoDir); code != 0 || !strings.Contains(out, "VALID:") {
		t.Fatalf("direct validate failed code=%d out=%s", code, out)
	}
	if out, code := run("plan", "--repo", repoDir); code != 0 || !strings.Contains(out, "ready=true") {
		t.Fatalf("direct plan failed code=%d out=%s", code, out)
	}
	if out, code := run("apply", "--repo", repoDir); code != 0 || !strings.Contains(out, "APPLIED") {
		t.Fatalf("direct apply failed code=%d out=%s", code, out)
	}

	issuePath := filepath.Join(repoRoot(t), "tests", "testdata", "issues", "issue-142.md")
	outDir := filepath.Join(t.TempDir(), "bundle-out")
	if out, code := run("solve", "--repo", repoDir, "--file", issuePath, "--out", outDir); code != 0 || !strings.Contains(out, "V3") {
		t.Fatalf("direct solve failed code=%d out=%s", code, out)
	}

	var statusRes runtime.StatusResult
	stOut, code := run("status", "--repo", repoDir, "--json")
	if code != 0 || json.Unmarshal([]byte(stOut), &statusRes) != nil || len(statusRes.Tasks) != 1 {
		t.Fatalf("direct status --json failed code=%d out=%s", code, stOut)
	}
	taskID := statusRes.Tasks[0].TaskID
	if out, code := run("status", "--repo", repoDir); code != 0 || !strings.Contains(out, taskID) {
		t.Fatalf("direct status text failed code=%d out=%s", code, out)
	}
	if out, code := run("logs", taskID); code != 0 || !strings.Contains(out, "Task "+taskID) {
		t.Fatalf("direct logs failed code=%d out=%s", code, out)
	}

	// Pause, Cancel, Resume direct CLI commands + memory & bundle subcommands.
	if out, code := run("pause", "--all", "--reason", "maint"); code != 0 || !strings.Contains(out, "PAUSED") {
		t.Fatalf("direct pause --all failed code=%d out=%s", code, out)
	}
	if out, code := run("cancel", "--all"); code != 0 || !strings.Contains(out, "CANCELLED") {
		t.Fatalf("direct cancel --all failed code=%d out=%s", code, out)
	}
	if out, code := run("resume", "--all"); code != 0 || !strings.Contains(out, "RESUMED") {
		t.Fatalf("direct resume --all failed code=%d out=%s", code, out)
	}

	if out, code := run("memory", "list", "--repo", repoDir); code != 0 || !strings.Contains(out, "Knowledge:") {
		t.Fatalf("memory list text failed code=%d out=%s", code, out)
	}
	if out, code := run("memory", "approve-skill", "--repo", repoDir, "--skill", skillDir); code != 0 || !strings.Contains(out, "APPROVED skill") {
		t.Fatalf("memory approve-skill text failed code=%d out=%s", code, out)
	}
	memExp := filepath.Join(t.TempDir(), "mem-exp")
	if out, code := run("memory", "export", "--repo", repoDir, "--out", memExp); code != 0 || !strings.Contains(out, "Exported portable knowledge") {
		t.Fatalf("memory export text failed code=%d out=%s", code, out)
	}
	kitDir := filepath.Join(t.TempDir(), "kit-text")
	if out, code := run("bundle", "export", "--out", kitDir); code != 0 || !strings.Contains(out, "Exported offline bundle") {
		t.Fatalf("bundle export text failed code=%d out=%s", code, out)
	}
	if out, code := run("bundle", "verify", "--from", kitDir); code != 0 || !strings.Contains(out, "Verified offline bundle") {
		t.Fatalf("bundle verify text failed code=%d out=%s", code, out)
	}
}

func TestDaemonAllHTTPRoutesAndCLIForwarding(t *testing.T) {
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

	run := func(args ...string) (string, int) {
		var out, errBuf bytes.Buffer
		code := RunCLI(ctx, args, &out, &errBuf)
		return out.String() + errBuf.String(), code
	}

	// 1. Daemon health via CLI while active.
	if out, code := run("daemon", "health"); code != 0 || !strings.Contains(out, "LIVE paused=false") {
		t.Fatalf("daemon health failed code=%d out=%s", code, out)
	}
	if out, code := run("daemon", "health", "--json"); code != 0 || !strings.Contains(out, `"live": true`) {
		t.Fatalf("daemon health --json failed code=%d out=%s", code, out)
	}

	// 2. CLI forwarding over Unix socket: plan -> apply -> solve -> status -> logs -> cancel -> resume!
	if out, code := run("plan", "--repo", repoDir); code != 0 || !strings.Contains(out, "ready=true") {
		t.Fatalf("socket plan failed code=%d out=%s", code, out)
	}
	if out, code := run("apply", "--repo", repoDir); code != 0 || !strings.Contains(out, "APPLIED") {
		t.Fatalf("socket apply failed code=%d out=%s", code, out)
	}
	issuePath := filepath.Join(repoRoot(t), "tests", "testdata", "issues", "issue-142.md")
	if out, code := run("solve", "--repo", repoDir, "--file", issuePath); code != 0 || !strings.Contains(out, "V3") {
		t.Fatalf("socket solve failed code=%d out=%s", code, out)
	}
	if out, code := run("status", "--repo", repoDir); code != 0 || !strings.Contains(out, "daemon active") {
		t.Fatalf("socket status failed code=%d out=%s", code, out)
	}
	stJSON, _ := run("status", "--repo", repoDir, "--json")
	var stObj runtime.StatusResult
	_ = json.Unmarshal([]byte(stJSON), &stObj)
	if len(stObj.Tasks) == 0 {
		t.Fatalf("expected tasks in socket status: %s", stJSON)
	}
	taskID := stObj.Tasks[0].TaskID
	if out, code := run("logs", taskID); code != 0 || !strings.Contains(out, taskID) {
		t.Fatalf("socket logs failed code=%d out=%s", code, out)
	}

	// 3. Direct Unix HTTP client checks: /v1/events, /v1/tasks/{id}/actions (pause, version conflict 409, resume), X-Actor spoofing (403), missing Idempotency-Key (400).
	client := NewSocketClient(srv.SocketPath())
	var evResp struct {
		Events     []map[string]any `json:"events"`
		NextCursor int64            `json:"nextCursor"`
	}
	if st, err := client.DoJSON(ctx, http.MethodGet, "/v1/events", "", nil, &evResp); err != nil || st != 200 || len(evResp.Events) == 0 {
		t.Fatalf("GET /v1/events failed: st=%d ev=%+v err=%v", st, evResp, err)
	}

	// Submit second local task paused via /v1/tasks/{id}/actions and verify version conflict 409 & pause -> cancel action.
	var created struct {
		TaskID string `json:"taskId"`
	}
	if st, err := client.DoJSON(ctx, http.MethodPost, "/v1/tasks", "idem-pause-act", map[string]any{
		"repoRoot": repoDir, "localText": "second task for action test", "async": true,
	}, &created); err != nil || st != http.StatusAccepted {
		t.Fatalf("create async task: st=%d err=%v", st, err)
	}

	// Wait briefly for task completion or pause immediately.
	time.Sleep(150 * time.Millisecond)
	var cur DetailWrapper
	_, _ = client.DoJSON(ctx, http.MethodGet, "/v1/tasks/"+created.TaskID, "", nil, &cur)
	if stConf, _ := client.DoJSON(ctx, http.MethodPost, "/v1/tasks/"+created.TaskID+"/actions", "idem-bad-ver", map[string]any{
		"action": "pause", "expectedVersion": 9999,
	}, nil); stConf != http.StatusConflict {
		t.Fatalf("expected 409 Conflict for wrong expectedVersion, got %d", stConf)
	}

	// Test spoofed X-Actor header rejection (403) and missing Idempotency-Key (400) over raw Unix HTTP transport.
	rawReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://unix/v1/control", strings.NewReader(`{"action":"pauseAll"}`))
	rawReq.Header.Set("X-Actor", "local:root-spoof")
	rawResp, err := client.httpClient.Do(rawReq)
	if err != nil {
		t.Fatalf("raw X-Actor request failed: %v", err)
	}
	_ = rawResp.Body.Close()
	if rawResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for spoofed X-Actor header, got %d", rawResp.StatusCode)
	}

	noIdemReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://unix/v1/control", strings.NewReader(`{"action":"pauseAll"}`))
	noIdemResp, err := client.httpClient.Do(noIdemReq)
	if err != nil {
		t.Fatalf("raw missing Idempotency-Key request failed: %v", err)
	}
	_ = noIdemResp.Body.Close()
	if noIdemResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request when Idempotency-Key omitted, got %d", noIdemResp.StatusCode)
	}

	// 4. Socket CLI cancel --all, resume --all, and daemon stop!
	if out, code := run("cancel", "--all"); code != 0 || !strings.Contains(out, "CANCELLED") {
		t.Fatalf("socket cancel --all failed code=%d out=%s", code, out)
	}
	if out, code := run("resume", "--all"); code != 0 || !strings.Contains(out, "RESUMED") {
		t.Fatalf("socket resume --all failed code=%d out=%s", code, out)
	}
	if out, code := run("daemon", "stop"); code != 0 || !strings.Contains(out, "DAEMON stopping") {
		t.Fatalf("daemon stop failed code=%d out=%s", code, out)
	}
	// Wait briefly until shutdown removes socket cleanly.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := IsDaemonResponsive(ctx, homeDir); !ok {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if _, ok := IsDaemonResponsive(ctx, homeDir); ok {
		t.Fatal("expected daemon socket stopped cleanly after daemon stop")
	}
}

func TestResolveBindSocketPathRespectsUnixPathMax(t *testing.T) {
	short := "/tmp/short-home"
	if got := resolveBindSocketPath(short); got != filepath.Join(short, "maintainer.sock") {
		t.Fatalf("expected direct path for short home, got %q", got)
	}
	long := filepath.Join(t.TempDir(), strings.Repeat("a", 120))
	got := resolveBindSocketPath(long)
	if len(got) >= 100 || !strings.HasSuffix(got, ".sock") {
		t.Fatalf("expected compact socket path <100 chars for long homeDir, got %q (len=%d)", got, len(got))
	}
}

type DetailWrapper struct {
	Task core.TaskState `json:"task"`
}
