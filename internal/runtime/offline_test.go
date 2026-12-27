package runtime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/RavaniRoshan/maintai/internal/core"
)

func TestOfflineKitAndLocalEndpointLossPausesWithoutFallbackT14(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap unavailable")
	}
	ctx := context.Background()
	root := repoRoot(t)
	repoDir := initOrdersFixtureRepo(t)
	homeDir := filepath.Join(t.TempDir(), "home")

	// 1. Export and verify offline kit without network calls.
	svc, err := NewService(ctx, homeDir, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	kitDir := filepath.Join(t.TempDir(), "offline-kit")
	if err := svc.ExportOfflineKit(ctx, kitDir); err != nil {
		t.Fatalf("ExportOfflineKit: %v", err)
	}
	if err := svc.VerifyOfflineKit(ctx, kitDir); err != nil {
		t.Fatalf("VerifyOfflineKit valid: %v", err)
	}
	// Tampering one schema file inside offline kit fails checksum verification.
	_ = os.WriteFile(filepath.Join(kitDir, "contracts", "request.schema.json"), []byte("{}"), 0o644)
	if err := svc.VerifyOfflineKit(ctx, kitDir); core.ExitCodeOf(err) != core.ExitBlocked {
		t.Fatalf("expected ExitBlocked on tampered offline kit, got %d (%v)", core.ExitCodeOf(err), err)
	}

	// 2. Local model server works for task 1, then stops -> task 2 pauses with zero external fallback (T14).
	var modelUp atomic.Bool
	modelUp.Store(true)
	modelSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !modelUp.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer modelSrv.Close()

	adapterPath := filepath.Join(root, "tests", "testdata", "adapters", "fixture-agent.py")
	cfg := `version: 1
engines:
  local-worker:
    adapterType: executable
    command: ["python3", "` + adapterPath + `"]
    sandbox: bwrap
    networkPolicy: deny
    modelDestination: local-only
    endpointURL: "` + modelSrv.URL + `"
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
	_ = os.WriteFile(filepath.Join(homeDir, "installation.yaml"), []byte(cfg), 0o600)

	// Task 1 succeeds while local model server is up.
	issueFile := filepath.Join(root, "tests", "testdata", "issues", "issue-142.md")
	res1, err := svc.Solve(ctx, SolveInput{RepoRoot: repoDir, Actor: "local:shiva", FilePath: issueFile})
	if err != nil || res1.Evidence.Grade != core.GradeV3 {
		t.Fatalf("Task 1 expected V3 ready, got %+v err=%v", res1, err)
	}

	// Stop local model endpoint -> Task 2 must fail/pause cleanly with ExitMissingCapability (no external fallback!).
	modelUp.Store(false)
	modelSrv.Close()
	if _, err := svc.Solve(ctx, SolveInput{RepoRoot: repoDir, Actor: "local:shiva", LocalText: "second offline task"}); core.ExitCodeOf(err) != core.ExitMissingCapability {
		t.Fatalf("expected ExitMissingCapability when local model endpoint stopped, got %d (%v)", core.ExitCodeOf(err), err)
	}

	// Reject non-loopback external URL when modelDestination=local-only.
	badCfg := `version: 1
engines:
  local-worker:
    adapterType: executable
    command: ["python3", "` + adapterPath + `"]
    sandbox: bwrap
    networkPolicy: deny
    modelDestination: local-only
    endpointURL: "https://api.openai.com/v1"
checks:
  unit-tests:
    argv: ["pytest"]
    workdir: "."
    timeout: 60
    kind: pytest
`
	_ = os.WriteFile(filepath.Join(homeDir, "installation.yaml"), []byte(badCfg), 0o600)
	if _, err := svc.Solve(ctx, SolveInput{RepoRoot: repoDir, Actor: "local:shiva", LocalText: "blocked external"}); core.ExitCodeOf(err) != core.ExitAuthDenied {
		t.Fatalf("expected ExitAuthDenied for external URL in local-only mode, got %d (%v)", core.ExitCodeOf(err), err)
	}
}
