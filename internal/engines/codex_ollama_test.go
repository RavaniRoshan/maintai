package engines

import (
	"context"
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/policy"
)

func TestBuildCodexExecArgvSetsNonInteractiveApprovalPolicy(t *testing.T) {
	req := core.AdapterRequest{
		Version: 1,
		TaskID:  "t_1",
		RunID:   "r_1",
		Mode:    core.ModeImplement,
	}
	binding := policy.EngineBinding{
		AdapterType:      "codex",
		ModelDestination: "local-only",
		LocalProvider:    "ollama",
		Model:            "qwen2.5-coder:3b",
	}
	argv := BuildCodexExecArgv("/usr/local/bin/codex", req, binding)
	foundApproval := false
	for i := 0; i+1 < len(argv); i++ {
		if argv[i] == "-c" && strings.Contains(argv[i+1], `approval_policy="never"`) {
			foundApproval = true
			break
		}
	}
	if !foundApproval {
		t.Fatalf("expected -c approval_policy=\"never\" in BuildCodexExecArgv so sandboxed codex exec can run tools autonomously, got %v", argv)
	}
	if !slices.Contains(argv, "--local-provider") || !slices.Contains(argv, "qwen2.5-coder:3b") {
		t.Fatalf("expected --local-provider ollama and -m qwen2.5-coder:3b in %v", argv)
	}
}

func TestNormalizeCodexJSONLRealOllamaTrace(t *testing.T) {
	// Real JSONL trace captured from codex-cli 0.180.0 with --oss --local-provider ollama -m qwen2.5-coder:3b.
	trace := strings.Join([]string{
		`{"type":"thread.started","thread_id":"01a2b7ba-e352-76f0-a51b-dfd49b77f99c"}`,
		`{"type":"item.completed","item":{"id":"item_0","type":"error","message":"Model metadata for ` + "`qwen2.5-coder:3b`" + ` not found. Defaulting to fallback metadata; this can degrade performance and cause issues.","severity":"warning"}}`,
		`{"type":"turn.started"}`,
		`{"type":"item.completed","item":{"id":"item_1","type":"agent_message","text":"Updated pagination clamping."}}`,
		`{"type":"turn.completed","usage":{"input_tokens":964,"cached_input_tokens":0,"cache_write_input_tokens":0,"output_tokens":32,"reasoning_output_tokens":0}}`,
	}, "\n")

	events, err := NormalizeCodexJSONL("t_real", "r_real", []byte(trace))
	if err != nil {
		t.Fatalf("NormalizeCodexJSONL failed on valid trace: %v", err)
	}
	var sawWarningProgress, sawAgentProgress, sawUsage, sawResult bool
	for _, ev := range events {
		switch ev.Type {
		case "progress":
			var p struct {
				Message string `json:"message"`
			}
			_ = json.Unmarshal(ev.Data, &p)
			if strings.Contains(p.Message, "Model metadata") {
				sawWarningProgress = true
			}
			if strings.Contains(p.Message, "Updated pagination clamping") {
				sawAgentProgress = true
			}
		case "usage":
			sawUsage = true
		case "result":
			sawResult = true
		case "error":
			t.Fatalf("unexpected fatal error event for warning item: %s", string(ev.Data))
		}
	}
	if !sawWarningProgress {
		t.Fatalf("expected item.message warning surfaced as progress, got events=%+v", events)
	}
	if !sawAgentProgress || !sawUsage || !sawResult {
		t.Fatalf("expected agent progress, usage, and result events, got %+v", events)
	}
}

func TestCodexAdapterProbeResolvedInBwrapWithEmptyCommand(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap not available")
	}
	if _, err := exec.LookPath("codex"); err != nil {
		t.Skip("codex CLI not installed")
	}
	adapter := CodexAdapter{}
	caps, err := adapter.Probe(context.Background(), policy.EngineBinding{
		AdapterType: "codex",
		Sandbox:     "bwrap",
	})
	if err != nil || !caps.SupportsCancellation {
		t.Fatalf("expected CodexAdapter.Probe in bwrap with empty Command to resolve codex via PATH+symlinks, got caps=%+v err=%v", caps, err)
	}
}
