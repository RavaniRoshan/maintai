package engines

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/policy"
	"github.com/RavaniRoshan/maintai/internal/workspace"
)

// CodexAdapter integrates `codex exec --json` into the Adapter v1 interface (§20).
type CodexAdapter struct {
	validator *policy.Validator
}

// NewCodexAdapter creates a CodexAdapter.
func NewCodexAdapter(v *policy.Validator) *CodexAdapter {
	return &CodexAdapter{validator: v}
}

// BuildCodexExecArgv produces a shell-free argument slice for `codex exec`.
func BuildCodexExecArgv(bin string, req core.AdapterRequest, binding policy.EngineBinding) []string {
	if bin == "" {
		bin = "codex"
	}
	sandboxMode := "workspace-write"
	if req.Mode == core.ModeInvestigate {
		sandboxMode = "read-only"
	}
	args := []string{
		bin, "exec",
		"--json",
		"--ephemeral",
		"--ignore-user-config",
		"--ignore-rules",
		"--skip-git-repo-check",
		"-c", `approval_policy="never"`,
		"--sandbox", sandboxMode,
	}
	if binding.ModelDestination == "local-only" || binding.ModelDestination == "private-lan" {
		args = append(args, "--oss")
		provider := binding.LocalProvider
		if provider == "" {
			provider = "ollama"
		}
		args = append(args, "--local-provider", provider)
	}
	if binding.Model != "" {
		args = append(args, "-m", binding.Model)
	}
	args = append(args, "-")
	return args
}

// Probe verifies the installed codex CLI supports non-interactive JSON execution without contacting any model API.
func (c *CodexAdapter) Probe(ctx context.Context, binding policy.EngineBinding) (AdapterCapabilities, error) {
	bin := "codex"
	if len(binding.Command) > 0 && binding.Command[0] != "" {
		bin = binding.Command[0]
	}
	out, err := exec.CommandContext(ctx, bin, "exec", "--help").CombinedOutput()
	if err != nil {
		return AdapterCapabilities{}, core.MissingCapability("codex_probe_failed", fmt.Sprintf("codex exec --help failed: %v", err))
	}
	help := string(out)
	if !strings.Contains(help, "--json") || !strings.Contains(help, "--ephemeral") || !strings.Contains(help, "--sandbox") {
		return AdapterCapabilities{}, core.MissingCapability("codex_flags_unsupported", "installed codex binary lacks required --json/--ephemeral/--sandbox flags")
	}
	return AdapterCapabilities{
		ProtocolVersion:      1,
		Engine:               "codex",
		SupportedModes:       []string{"investigate", "implement", "revise"},
		SupportsCancellation: true,
		SupportsMetering:     true,
	}, nil
}

// Execute runs `codex exec --json` in a disposable workspace with a strict bounded prompt.
func (c *CodexAdapter) Execute(ctx context.Context, binding policy.EngineBinding, ws *workspace.SandboxWorkspace, req core.AdapterRequest) (AdapterResult, error) {
	if c.validator != nil {
		if err := c.validator.ValidateRequest(req); err != nil {
			return AdapterResult{}, err
		}
	}
	if err := ws.MaterializeDisposableGit(ctx); err != nil {
		return AdapterResult{}, core.WrapBlocked("codex_git_init_failed", "failed to prepare disposable git root for codex", err)
	}

	bin := "codex"
	if len(binding.Command) > 0 && binding.Command[0] != "" {
		bin = binding.Command[0]
	}
	if (binding.Sandbox == "" || binding.Sandbox == "bwrap") && !filepath.IsAbs(bin) {
		if resolved, lookErr := exec.LookPath(bin); lookErr == nil {
			bin = resolved
		}
	}
	argv := BuildCodexExecArgv(bin, req, binding)
	prompt := fmt.Sprintf("Task %s (%s)\nAllowed writePaths: %s\nObjective:\n%s\n",
		req.TaskID, req.Mode, strings.Join(req.WritePaths, ", "), req.Objective)

	sbRes, err := workspace.RunInSandbox(ctx, workspace.SandboxSpec{
		Backend:        binding.Sandbox,
		Image:          binding.Image,
		NetworkPolicy:  binding.NetworkPolicy,
		WorkDir:        ws.WorkDir,
		ScratchDir:     ws.ScratchDir,
		TimeoutSeconds: req.Limits.RemainingSeconds,
		MaxOutputBytes: req.Limits.MaxOutputBytes,
		ExtraROPaths:   workspace.ExtraROPathsForCommand(argv),
		Env:            binding.Env,
	}, argv, []byte(prompt))

	events, normErr := NormalizeCodexJSONL(req.TaskID, req.RunID, sbRes.Stdout)
	if normErr != nil {
		if err != nil {
			return AdapterResult{Stderr: sbRes.Stderr}, err
		}
		return AdapterResult{Stderr: sbRes.Stderr}, normErr
	}

	var encoded bytes.Buffer
	for _, ev := range events {
		b, _ := json.Marshal(ev)
		encoded.Write(b)
		encoded.WriteByte('\n')
	}
	validated, valErr := ValidateEventStream(c.validator, req.TaskID, req.RunID, encoded.Bytes())
	if valErr != nil {
		return AdapterResult{Stderr: sbRes.Stderr}, valErr
	}

	res := AdapterResult{Events: validated, Stderr: sbRes.Stderr}
	for _, ev := range validated {
		if ev.Type == "usage" {
			var u core.UsageData
			if json.Unmarshal(ev.Data, &u) == nil {
				res.Usage = &u
			}
		} else if ev.Type == "result" {
			var r core.ResultData
			if json.Unmarshal(ev.Data, &r) == nil {
				res.TerminalOutcome = r.Outcome
				res.Summary = core.Redact(r.Summary)
			}
		} else if ev.Type == "error" {
			var e core.ErrorData
			if json.Unmarshal(ev.Data, &e) == nil {
				return res, core.Blocked(e.Code, e.Message)
			}
		}
	}
	if err != nil {
		return res, err
	}
	return res, nil
}

// NormalizeCodexJSONL translates Codex CLI `--json` JSONL events into Adapter v1 events.
func NormalizeCodexJSONL(taskID, runID string, raw []byte) ([]core.AdapterEvent, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, core.Blocked("empty_codex_output", "codex emitted no JSONL output")
	}

	var events []core.AdapterEvent
	seq := 0
	var lastSummary string
	var inputTok, outputTok int
	var hasUsage bool
	var termErr *core.ErrorData

	for _, line := range strings.Split(trimmed, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			return nil, core.WrapBlocked("malformed_codex_jsonl", "invalid JSON line from codex", err)
		}
		typ, _ := obj["type"].(string)
		switch typ {
		case "item.completed":
			if item, ok := obj["item"].(map[string]any); ok {
				itemType, _ := item["type"].(string)
				text, _ := item["text"].(string)
				msg, _ := item["message"].(string)
				if text == "" {
					text = msg
				}
				if text == "" {
					if cmd, ok := item["command"].(string); ok && cmd != "" {
						text = "command: " + cmd
					}
				}
				text = strings.TrimSpace(text)
				if text != "" {
					// Preserve summary for substantive agent output rather than non-fatal metadata warnings.
					if itemType != "error" {
						lastSummary = text
					}
					seq++
					data, _ := json.Marshal(core.ProgressData{Message: truncate(core.Redact(text), 4000)})
					events = append(events, core.AdapterEvent{
						Version: 1, TaskID: taskID, RunID: runID, Sequence: seq, Type: "progress", Data: data,
					})
				}
			}
		case "turn.completed":
			if usage, ok := obj["usage"].(map[string]any); ok {
				inF, _ := usage["input_tokens"].(float64)
				outF, _ := usage["output_tokens"].(float64)
				inputTok += int(inF)
				outputTok += int(outF)
				hasUsage = true
			}
		case "error", "turn.failed":
			msg, _ := obj["message"].(string)
			if msg == "" {
				if errObj, ok := obj["error"].(map[string]any); ok {
					msg, _ = errObj["message"].(string)
				}
			}
			if msg == "" {
				msg = "codex turn failed"
			}
			termErr = &core.ErrorData{Code: "codex_turn_failed", Message: core.Redact(truncate(msg, 4000))}
		}
	}

	if hasUsage {
		seq++
		data, _ := json.Marshal(core.UsageData{
			InputTokens:   inputTok,
			OutputTokens:  outputTok,
			CostMicrosUSD: nil,
		})
		events = append(events, core.AdapterEvent{
			Version: 1, TaskID: taskID, RunID: runID, Sequence: seq, Type: "usage", Data: data,
		})
	}

	seq++
	if termErr != nil {
		data, _ := json.Marshal(termErr)
		events = append(events, core.AdapterEvent{
			Version: 1, TaskID: taskID, RunID: runID, Sequence: seq, Type: "error", Data: data,
		})
		return events, nil
	}
	if lastSummary == "" {
		lastSummary = "Codex execution finished."
	}
	data, _ := json.Marshal(core.ResultData{
		Outcome: "proposed",
		Summary: core.Redact(truncate(lastSummary, 4000)),
	})
	events = append(events, core.AdapterEvent{
		Version: 1, TaskID: taskID, RunID: runID, Sequence: seq, Type: "result", Data: data,
	})
	return events, nil
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}
