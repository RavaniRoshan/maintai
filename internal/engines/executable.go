package engines

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/policy"
	"github.com/RavaniRoshan/maintai/internal/workspace"
)

// ExecutableAdapter invokes an operator-bound generic protocol v1 executable inside the sandbox.
type ExecutableAdapter struct {
	validator    *policy.Validator
	extraROPaths []string
}

// NewExecutableAdapter constructs a protocol v1 ExecutableAdapter.
func NewExecutableAdapter(v *policy.Validator, extraROPaths []string) *ExecutableAdapter {
	return &ExecutableAdapter{
		validator:    v,
		extraROPaths: extraROPaths,
	}
}

// Probe checks protocol v1 compatibility before sending repository inputs (§20).
func (a *ExecutableAdapter) Probe(ctx context.Context, binding policy.EngineBinding) (AdapterCapabilities, error) {
	if len(binding.Command) == 0 {
		return AdapterCapabilities{}, core.MissingCapability("engine_command_missing", "engine command binding is empty")
	}
	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	var stdoutBytes []byte
	if (binding.Sandbox == "podman" || binding.Sandbox == "docker") && binding.Image != "" {
		tmpRoot, err := os.MkdirTemp("", "maintai-probe-*")
		if err != nil {
			return AdapterCapabilities{}, err
		}
		defer os.RemoveAll(tmpRoot)
		probeArgv := append(append([]string(nil), binding.Command...), "--probe")
		sbRes, runErr := workspace.RunInSandbox(probeCtx, workspace.SandboxSpec{
			Backend:        binding.Sandbox,
			Image:          binding.Image,
			NetworkPolicy:  "deny",
			WorkDir:        tmpRoot,
			ScratchDir:     tmpRoot,
			TimeoutSeconds: 15,
			ExtraROPaths:   append(append([]string(nil), a.extraROPaths...), workspace.ExtraROPathsForCommand(binding.Command)...),
			Env:            binding.Env,
		}, probeArgv, nil)
		if runErr != nil {
			return AdapterCapabilities{}, core.MissingCapability("engine_probe_failed", fmt.Sprintf("container engine probe failed: %v (%s)", runErr, core.Redact(strings.TrimSpace(sbRes.Stderr))))
		}
		stdoutBytes = sbRes.Stdout
	} else {
		args := append(append([]string(nil), binding.Command[1:]...), "--probe")
		cmd := exec.CommandContext(probeCtx, binding.Command[0], args...)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			return AdapterCapabilities{}, core.MissingCapability("engine_probe_failed", fmt.Sprintf("engine probe failed: %v (%s)", err, core.Redact(strings.TrimSpace(stderr.String()))))
		}
		stdoutBytes = stdout.Bytes()
	}

	var caps AdapterCapabilities
	if err := json.Unmarshal(stdoutBytes, &caps); err != nil {
		return AdapterCapabilities{}, core.Blocked("engine_probe_malformed", fmt.Sprintf("invalid probe JSON: %v", err))
	}
	if caps.ProtocolVersion != 1 {
		return AdapterCapabilities{}, core.MissingCapability("unsupported_protocol_version", fmt.Sprintf("unsupported protocolVersion %d (expected 1)", caps.ProtocolVersion))
	}
	return caps, nil
}

// Execute runs the Adapter v1 stdin/stdout NDJSON stream protocol inside the workspace sandbox.
func (a *ExecutableAdapter) Execute(ctx context.Context, binding policy.EngineBinding, ws *workspace.SandboxWorkspace, req core.AdapterRequest) (AdapterResult, error) {
	if len(binding.Command) == 0 {
		return AdapterResult{}, core.MissingCapability("engine_command_missing", "engine command binding is empty")
	}
	if a.validator != nil {
		if err := a.validator.ValidateRequest(req); err != nil {
			return AdapterResult{}, err
		}
	}

	reqBytes, err := json.Marshal(req)
	if err != nil {
		return AdapterResult{}, core.InvalidInput("marshal_request", err.Error())
	}

	sbRes, err := workspace.RunInSandbox(ctx, workspace.SandboxSpec{
		Backend:        binding.Sandbox,
		Image:          binding.Image,
		NetworkPolicy:  binding.NetworkPolicy,
		WorkDir:        ws.WorkDir,
		ScratchDir:     ws.ScratchDir,
		TimeoutSeconds: req.Limits.RemainingSeconds,
		MaxOutputBytes: req.Limits.MaxOutputBytes,
		ExtraROPaths:   a.extraROPaths,
		Env:            binding.Env,
	}, binding.Command, reqBytes)

	// Even if process returned non-zero, parse NDJSON events first if present to preserve structured error messages.
	events, parseErr := ValidateEventStream(a.validator, req.TaskID, req.RunID, sbRes.Stdout)
	if parseErr != nil {
		if err != nil && core.ExitCodeOf(err) != core.ExitBlocked {
			return AdapterResult{Stderr: sbRes.Stderr}, err
		}
		return AdapterResult{Stderr: sbRes.Stderr}, parseErr
	}

	result := AdapterResult{
		Events: events,
		Stderr: sbRes.Stderr,
	}

	var aggUsage *core.UsageData
	unknownCost := false
	for _, ev := range events {
		switch ev.Type {
		case "usage":
			var u core.UsageData
			if err := json.Unmarshal(ev.Data, &u); err == nil {
				if aggUsage == nil {
					aggUsage = &core.UsageData{}
				}
				aggUsage.InputTokens += u.InputTokens
				aggUsage.OutputTokens += u.OutputTokens
				if u.CostMicrosUSD == nil {
					unknownCost = true
					aggUsage.CostMicrosUSD = nil
				} else if !unknownCost {
					var prev int64
					if aggUsage.CostMicrosUSD != nil {
						prev = *aggUsage.CostMicrosUSD
					}
					sum := prev + *u.CostMicrosUSD
					aggUsage.CostMicrosUSD = &sum
				}
			}
		case "result":
			var r core.ResultData
			if err := json.Unmarshal(ev.Data, &r); err == nil {
				result.TerminalOutcome = r.Outcome
				result.Summary = core.Redact(r.Summary)
			}
		case "error":
			var e core.ErrorData
			if err := json.Unmarshal(ev.Data, &e); err == nil {
				return result, core.Blocked(e.Code, e.Message)
			}
		}
	}
	result.Usage = aggUsage

	if err != nil {
		return result, err
	}
	return result, nil
}

// ValidateEventStream validates NDJSON frame schema, linkage, monotonic sequences, and single terminal event (§20, T24).
func ValidateEventStream(v *policy.Validator, taskID, runID string, stdout []byte) ([]core.AdapterEvent, error) {
	trimmed := strings.TrimSpace(string(stdout))
	if trimmed == "" {
		return nil, core.Blocked("empty_adapter_stream", "adapter emitted no events on stdout")
	}

	lines := strings.Split(trimmed, "\n")
	events := make([]core.AdapterEvent, 0, len(lines))
	terminalSeen := false

	for idx, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			return nil, core.Blocked("blank_adapter_frame", "adapter emitted blank frame in NDJSON stream")
		}
		if terminalSeen {
			return nil, core.Blocked("events_after_terminal", "adapter emitted frames after terminal result/error event")
		}
		var ev core.AdapterEvent
		var err error
		if v != nil {
			ev, err = v.ParseEvent([]byte(line))
		} else {
			err = json.Unmarshal([]byte(line), &ev)
		}
		if err != nil {
			return nil, core.WrapBlocked("malformed_adapter_event", fmt.Sprintf("invalid adapter event at line %d", idx+1), err)
		}
		if ev.TaskID != taskID || ev.RunID != runID {
			return nil, core.Blocked("mismatched_event_ids", fmt.Sprintf("event IDs (%s/%s) do not match request (%s/%s)", ev.TaskID, ev.RunID, taskID, runID))
		}
		if ev.Sequence != idx+1 {
			return nil, core.Blocked("non_monotonic_sequence", fmt.Sprintf("expected sequence %d, got %d", idx+1, ev.Sequence))
		}
		if ev.Type == "result" || ev.Type == "error" {
			terminalSeen = true
		}
		events = append(events, ev)
	}

	if !terminalSeen {
		return nil, core.Blocked("missing_terminal_event", "adapter stream ended without terminal result or error event")
	}
	return events, nil
}
