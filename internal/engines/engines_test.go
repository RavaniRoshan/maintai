package engines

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

func initOrdersRepo(t *testing.T) (string, string) {
	t.Helper()
	root := repoRoot(t)
	src := filepath.Join(root, "tests", "testdata", "fixtures", "orders-py")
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

func TestExecutableAdapterRunsProtocolAndRejectsMalformed(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap unavailable")
	}
	ctx := context.Background()
	root := repoRoot(t)
	v, err := policy.NewEmbeddedValidator()
	if err != nil {
		t.Fatalf("NewEmbeddedValidator: %v", err)
	}
	repoDir, base := initOrdersRepo(t)
	ws, err := workspace.PrepareSandboxWorkspace(ctx, t.TempDir(), repoDir, base, "run-eng")
	if err != nil {
		t.Fatalf("PrepareSandboxWorkspace: %v", err)
	}
	defer ws.Cleanup()

	adapterScript := filepath.Join(root, "tests", "testdata", "adapters", "fixture-agent.py")
	binding := policy.EngineBinding{
		AdapterType:   "executable",
		Command:       []string{"python3", adapterScript},
		Sandbox:       "bwrap",
		NetworkPolicy: "deny",
		Env:           map[string]string{"MAINTAINER_FIXTURE_MODE": "fix-orders"},
	}

	adapter := NewExecutableAdapter(v, []string{filepath.Join(root, "tests", "testdata", "adapters")})
	caps, err := adapter.Probe(ctx, binding)
	if err != nil || caps.ProtocolVersion != 1 {
		t.Fatalf("Probe: %+v err=%v", caps, err)
	}

	req := core.AdapterRequest{
		Version:     1,
		TaskID:      "t_142",
		RunID:       "r_01",
		Base:        base,
		Mode:        core.ModeImplement,
		WritePaths:  []string{"src/orders", "tests/orders"},
		Objective:   "Fix exact page multiple pagination bug.",
		ContextRefs: []string{"issue-142"},
		Limits: core.AdapterLimits{
			RemainingSeconds:  30,
			RemainingAttempts: 1,
			MaxOutputBytes:    65536,
		},
	}

	res, err := adapter.Execute(ctx, binding, ws, req)
	if err != nil {
		t.Fatalf("Execute fix-orders: %v", err)
	}
	if res.TerminalOutcome != "proposed" || len(res.Events) != 3 {
		t.Fatalf("unexpected execute result: %+v", res)
	}
	if res.Usage == nil || res.Usage.InputTokens != 420 || res.Usage.CostMicrosUSD != nil {
		t.Fatalf("expected unknown CostMicrosUSD nil and 420 input tokens, got %+v", res.Usage)
	}

	// Malformed stream must fail closed (T24).
	badBinding := binding
	badBinding.Env = map[string]string{"MAINTAINER_FIXTURE_MODE": "malformed-stream"}
	if _, err := adapter.Execute(ctx, badBinding, ws, req); core.ExitCodeOf(err) != core.ExitBlocked {
		t.Fatalf("expected ExitBlocked for malformed stream, got %d (%v)", core.ExitCodeOf(err), err)
	}

	// Missing terminal event must fail closed (T24).
	noTermBinding := binding
	noTermBinding.Env = map[string]string{"MAINTAINER_FIXTURE_MODE": "missing-terminal"}
	if _, err := adapter.Execute(ctx, noTermBinding, ws, req); core.ExitCodeOf(err) != core.ExitBlocked {
		t.Fatalf("expected ExitBlocked for missing terminal event, got %d (%v)", core.ExitCodeOf(err), err)
	}
}

func TestCodexAdapterBuildsControlledCommandAndNormalizesEvents(t *testing.T) {
	req := core.AdapterRequest{
		Version:     1,
		TaskID:      "t_142",
		RunID:       "r_01",
		Base:        strings.Repeat("1", 40),
		Mode:        core.ModeImplement,
		WritePaths:  []string{"src/orders", "tests/orders"},
		Objective:   "Fix pagination",
		ContextRefs: []string{"issue-142"},
		Limits:      core.AdapterLimits{RemainingSeconds: 60, RemainingAttempts: 1, MaxOutputBytes: 65536},
	}

	argv := BuildCodexExecArgv("codex", req, policy.EngineBinding{
		ModelDestination: "local-only",
		LocalProvider:    "ollama",
		Model:            "qwen2.5-coder:3b",
	})
	joined := strings.Join(argv, " ")
	if !strings.Contains(joined, "exec --json --ephemeral") || !strings.Contains(joined, "--sandbox workspace-write") ||
		!strings.Contains(joined, "--local-provider ollama") || !strings.Contains(joined, "-m qwen2.5-coder:3b") {
		t.Fatalf("unexpected codex argv: %v", argv)
	}

	// Verify read-only sandbox selected for investigate mode.
	invReq := req
	invReq.Mode = core.ModeInvestigate
	invReq.WritePaths = []string{}
	invArgv := BuildCodexExecArgv("codex", invReq, policy.EngineBinding{})
	if !strings.Contains(strings.Join(invArgv, " "), "--sandbox read-only") {
		t.Fatalf("expected read-only sandbox for investigate mode, got %v", invArgv)
	}

	// Verify Codex JSONL normalization into Adapter v1 events.
	codexLines := strings.Join([]string{
		`{"type":"thread.started","thread_id":"th_1"}`,
		`{"type":"item.completed","item":{"type":"agent_message","text":"Inspecting pagination"}}`,
		`{"type":"turn.completed","usage":{"input_tokens":500,"output_tokens":120}}`,
	}, "\n")
	events, err := NormalizeCodexJSONL(req.TaskID, req.RunID, []byte(codexLines))
	if err != nil {
		t.Fatalf("NormalizeCodexJSONL: %v", err)
	}
	if len(events) != 3 || events[2].Type != "result" || events[1].Type != "usage" {
		t.Fatalf("unexpected normalized events: %+v", events)
	}
}

func TestCodexAdapterProbeAndExecuteInBwrap(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap unavailable")
	}
	ctx := context.Background()
	v, err := policy.NewEmbeddedValidator()
	if err != nil {
		t.Fatalf("NewEmbeddedValidator: %v", err)
	}
	adapter := NewCodexAdapter(v)

	// If real codex CLI is installed, verify Probe passes against `codex exec --help` without API calls.
	if realCodex, lookErr := exec.LookPath("codex"); lookErr == nil {
		caps, pErr := adapter.Probe(ctx, policy.EngineBinding{Command: []string{realCodex}})
		if pErr != nil || caps.Engine != "codex" || caps.ProtocolVersion != 1 {
			t.Fatalf("real codex Probe failed: %+v err=%v", caps, pErr)
		}
	}

	// Deterministic executable stub implementing `codex exec --help` and `codex exec --json ... -`.
	stubDir := t.TempDir()
	stubPath := filepath.Join(stubDir, "codex-stub")
	stubScript := `#!/usr/bin/env python3
import sys, json
if len(sys.argv) >= 3 and sys.argv[1] == "exec" and "--help" in sys.argv:
    print("Usage: codex exec --json --ephemeral --sandbox workspace-write --ignore-user-config --ignore-rules")
    sys.exit(0)
prompt = sys.stdin.read()
if "FORCE_FAIL" in prompt:
    print(json.dumps({"type": "error", "message": "failed bearer Bearer sk-proj-Secret1234567890abcd"}))
    sys.exit(1)
print(json.dumps({"type": "thread.started", "thread_id": "t1"}))
print(json.dumps({"type": "item.completed", "item": {"type": "agent_message", "text": "Patched pagination safely"}}))
print(json.dumps({"type": "turn.completed", "usage": {"input_tokens": 111, "output_tokens": 22}}))
`
	if err := os.WriteFile(stubPath, []byte(stubScript), 0o755); err != nil {
		t.Fatalf("write stub: %v", err)
	}

	repoDir, base := initOrdersRepo(t)
	ws, err := workspace.PrepareSandboxWorkspace(ctx, t.TempDir(), repoDir, base, "run-codex-stub")
	if err != nil {
		t.Fatalf("PrepareSandboxWorkspace: %v", err)
	}
	defer ws.Cleanup()

	binding := policy.EngineBinding{
		AdapterType:      "codex",
		Command:          []string{stubPath},
		Sandbox:          "bwrap",
		NetworkPolicy:    "deny",
		ModelDestination: "local-only",
	}
	caps, err := adapter.Probe(ctx, binding)
	if err != nil || !caps.SupportsCancellation {
		t.Fatalf("stub Probe failed: %+v err=%v", caps, err)
	}

	req := core.AdapterRequest{
		Version:     1,
		TaskID:      "t_codex",
		RunID:       "r_codex",
		Base:        base,
		Mode:        core.ModeImplement,
		WritePaths:  []string{"src/orders"},
		Objective:   "Implement fix",
		ContextRefs: []string{"issue-142"},
		Limits:      core.AdapterLimits{RemainingSeconds: 20, RemainingAttempts: 1, MaxOutputBytes: 65536},
	}

	// Place stub inside isolated temp $HOME/.local/bin which buildBwrapArgs mounts read-only cleanly.
	localBin := filepath.Join(t.TempDir(), ".local", "bin")
	_ = os.MkdirAll(localBin, 0o755)
	localStub := filepath.Join(localBin, "codex-stub")
	_ = os.WriteFile(localStub, []byte(stubScript), 0o755)
	t.Setenv("HOME", filepath.Dir(filepath.Dir(localBin)))
	binding.Command = []string{localStub}

	execRes, err := adapter.Execute(ctx, binding, ws, req)
	if err != nil {
		t.Fatalf("CodexAdapter.Execute failed: %v (stderr=%s)", err, execRes.Stderr)
	}
	if execRes.TerminalOutcome != "proposed" || execRes.Usage == nil || execRes.Usage.InputTokens != 111 {
		t.Fatalf("unexpected CodexAdapter result: %+v", execRes)
	}

	failReq := req
	failReq.Objective = "FORCE_FAIL"
	if _, err := adapter.Execute(ctx, binding, ws, failReq); core.ExitCodeOf(err) != core.ExitBlocked || strings.Contains(err.Error(), "Secret123456") {
		t.Fatalf("expected redacted ExitBlocked on FORCE_FAIL, got %d (%v)", core.ExitCodeOf(err), err)
	}
}
