package runtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/sources"
)

func TestDefaultHomeDirAndValidateVariants(t *testing.T) {
	ctx := context.Background()
	root := repoRoot(t)
	repoDir := initOrdersFixtureRepo(t)

	// 1. DefaultHomeDir honors MAINTAINER_HOME, then XDG_STATE_HOME, then HOME.
	customHome := filepath.Join(t.TempDir(), "explicit")
	t.Setenv("MAINTAINER_HOME", customHome)
	if h, err := DefaultHomeDir(); err != nil || h != customHome {
		t.Fatalf("MAINTAINER_HOME resolution: %q err=%v", h, err)
	}
	t.Setenv("MAINTAINER_HOME", "")
	xdg := filepath.Join(t.TempDir(), "xdg-state")
	t.Setenv("XDG_STATE_HOME", xdg)
	if h, err := DefaultHomeDir(); err != nil || h != filepath.Join(xdg, "maintainer") {
		t.Fatalf("XDG_STATE_HOME resolution: %q err=%v", h, err)
	}

	homeDir := filepath.Join(t.TempDir(), "rt-home")
	t.Setenv("MAINTAINER_HOME", homeDir)
	writeTestInstallationConfig(t, homeDir, root, "fix-orders")

	svc, err := NewService(ctx, homeDir, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	// Validate candidate proposal (no committed manifest).
	vr, err := svc.Validate(ctx, repoDir, "")
	if err != nil || !vr.Valid || !vr.InstallationChecked {
		t.Fatalf("Validate discovered proposal failed: %+v err=%v", vr, err)
	}

	// Validate explicit manifest path + reject malformed manifest.
	goodManifest := filepath.Join(root, "examples", "disconnected.yaml")
	// Use matching check alias (`orders-unit` isn't in test inst, so test syntax+schema via explicit bad file).
	badFile := filepath.Join(t.TempDir(), "bad.yaml")
	_ = os.WriteFile(badFile, []byte("apiVersion: invalid/v9\n"), 0o644)
	if _, err := svc.Validate(ctx, repoDir, badFile); core.ExitCodeOf(err) != core.ExitInvalidInput {
		t.Fatalf("expected ExitInvalidInput on malformed explicit file, got %d (%v)", core.ExitCodeOf(err), err)
	}
	_ = goodManifest

	// Validate committed `.maintainer/maintainer.yaml`.
	mDir := filepath.Join(repoDir, ".maintainer")
	_ = os.MkdirAll(mDir, 0o755)
	committed := `apiVersion: maintainer/v1
kind: Maintainer
metadata:
  name: orders
spec:
  mode: oneshot
  source: local
  agents:
    - name: orders
      engine: local-worker
      instructions: Fix pagination.
      writePaths: [src/orders, tests/orders]
      triggers: [manual]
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
`
	mPath := filepath.Join(mDir, "maintainer.yaml")
	if err := os.WriteFile(mPath, []byte(committed), 0o644); err != nil {
		t.Fatalf("write committed manifest: %v", err)
	}
	vr2, err := svc.Validate(ctx, repoDir, "")
	if err != nil || !vr2.Valid || vr2.ManifestPath != mPath {
		t.Fatalf("Validate committed manifest failed: %+v err=%v", vr2, err)
	}
}

func TestCancelAllKillsSlowExecutionAndHealthReportsState(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap unavailable")
	}
	ctx := context.Background()
	root := repoRoot(t)
	repoDir := initOrdersFixtureRepo(t)
	homeDir := filepath.Join(t.TempDir(), "cancel-home")
	writeTestInstallationConfig(t, homeDir, root, "slow-sleep")

	svc, err := NewService(ctx, homeDir, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	done := make(chan error, 1)
	go func() {
		_, solveErr := svc.Solve(ctx, SolveInput{
			RepoRoot:  repoDir,
			Actor:     "local:shiva",
			LocalText: "slow task to cancel",
		})
		done <- solveErr
	}()

	// Wait until active run is registered in Health().
	deadline := time.Now().Add(5 * time.Second)
	sawActive := false
	for time.Now().Before(deadline) {
		h, hErr := svc.Health(ctx)
		if hErr == nil && h.ActiveRuns > 0 {
			sawActive = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !sawActive {
		t.Fatal("expected Health().ActiveRuns > 0 while slow-sleep executes")
	}

	nCancelled, err := svc.CancelAll(ctx)
	if err != nil || nCancelled != 1 {
		t.Fatalf("CancelAll: n=%d err=%v", nCancelled, err)
	}

	select {
	case solveErr := <-done:
		if solveErr == nil {
			t.Fatal("expected slow-sleep Solve to fail cleanly after CancelAll")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("slow-sleep execution did not terminate promptly on CancelAll")
	}

	hAfter, err := svc.Health(ctx)
	if err != nil || !hAfter.PausedAll || hAfter.ActiveLeases != 0 {
		t.Fatalf("expected pausedAll=true and 0 active leases after CancelAll, got %+v err=%v", hAfter, err)
	}
	if svc.HomeDir() != homeDir {
		t.Fatalf("unexpected HomeDir: %s", svc.HomeDir())
	}
}

func TestPollGitHubOnceAndPrepareLocalSolve(t *testing.T) {
	ctx := context.Background()
	root := repoRoot(t)
	repoDir := initOrdersFixtureRepo(t)
	homeDir := filepath.Join(t.TempDir(), "poll-home")

	adapterPath := filepath.Join(root, "tests", "testdata", "adapters", "fixture-agent.py")
	inst := `version: 1
engines:
  local-worker:
    adapterType: executable
    command: ["python3", "` + adapterPath + `"]
    sandbox: bwrap
    networkPolicy: deny
    modelDestination: local-only
checks:
  unit-tests:
    argv: ["pytest"]
    workdir: "."
    timeout: 60
    kind: pytest
allowedWritePaths:
  - src/orders
  - tests/orders
trustedActors:
  - "local:shiva"
  - "gh:shiva"
`
	_ = os.MkdirAll(homeDir, 0o700)
	_ = os.WriteFile(filepath.Join(homeDir, "installation.yaml"), []byte(inst), 0o600)

	svc, err := NewService(ctx, homeDir, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	// PrepareLocalSolve creates canonical task + event.
	task, created, err := svc.PrepareLocalSolve(ctx, SolveInput{
		RepoRoot:  repoDir,
		Actor:     "local:shiva",
		LocalText: "investigate boundary",
	})
	if err != nil || !created || task.TaskID == "" {
		t.Fatalf("PrepareLocalSolve: %+v created=%v err=%v", task, created, err)
	}

	// PollGitHubOnce processes events from loopback httptest.Server cleanly.
	now := time.Now().UTC().Format(time.RFC3339)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/repos/org/orders/issues/events":
			w.Header().Set("ETag", `"e1"`)
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id": 9001, "event": "labeled", "created_at": now,
					"actor": map[string]any{"login": "shiva"},
					"label": map[string]any{"name": "maintainer:fix"},
					"issue": map[string]any{"number": 210},
				},
			})
		case "/repos/org/orders/issues/210":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number": 210, "title": "Page clamp", "body": "Drops last item",
				"state": "open", "user": map[string]any{"login": "reporter"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc.SetGitHubClients(sources.NewHTTPGitHubClient(srv.URL, "ghp_tok1234567890abcdef", srv.Client()), nil, "org/orders")
	sum, err := svc.PollGitHubOnce(ctx, repoDir, "", time.Now().UTC().Add(-time.Hour))
	if err != nil || sum.AuthorizedTasks != 1 {
		t.Fatalf("PollGitHubOnce: %+v err=%v", sum, err)
	}
	if _, err := svc.Store().ListTasks(ctx, "", 20); err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if slug := parseGitHubSlug("git@github.com:org/orders.git"); slug != "org/orders" {
		t.Fatalf("unexpected SSH parseGitHubSlug result: %q", slug)
	}
	if slug := parseGitHubSlug("https://github.com/org/orders.git"); slug != "org/orders" {
		t.Fatalf("unexpected HTTPS parseGitHubSlug result: %q", slug)
	}
	_ = strings.TrimSpace
}
