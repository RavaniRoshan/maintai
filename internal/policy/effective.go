package policy

import (
	"bytes"
	"fmt"
	"io"
	"slices"

	"github.com/RavaniRoshan/maintai/internal/core"
)

func bytesNewReader(b []byte) io.Reader {
	return bytes.NewReader(b)
}

// EffectivePolicy holds the resolved authority, paths, checks, engine, and limits for one agent.
type EffectivePolicy struct {
	Manifest       core.Manifest
	Agent          core.AgentSpec
	Engine         EngineBinding
	Checks         map[string]CheckBinding
	WritePaths     []string
	ProtectedPaths []string
	Limits         core.AgentLimits
	TrustedActors  []string
}

// ResolveEffectivePolicy computes effective permissions, required checks, protected paths, and tightest limits (§16).
func ResolveEffectivePolicy(m core.Manifest, agentName string, inst InstallationConfig) (EffectivePolicy, error) {
	var selected *core.AgentSpec
	if agentName == "" {
		if len(m.Spec.Agents) != 1 {
			return EffectivePolicy{}, core.InvalidInput("agent_selection_required", "multiple agents configured; specify --agent")
		}
		selected = &m.Spec.Agents[0]
	} else {
		for i := range m.Spec.Agents {
			if m.Spec.Agents[i].Name == agentName {
				selected = &m.Spec.Agents[i]
				break
			}
		}
		if selected == nil {
			return EffectivePolicy{}, core.InvalidInput("unknown_agent", fmt.Sprintf("agent %q not found in manifest", agentName))
		}
	}

	protected := UnionPaths(DefaultProtectedPaths, inst.ProtectedPaths)
	if err := ValidateWritePaths(selected.WritePaths, protected); err != nil {
		return EffectivePolicy{}, err
	}

	allowed := selected.WritePaths
	if len(inst.AllowedWritePaths) > 0 {
		allowed = IntersectWritePaths(selected.WritePaths, inst.AllowedWritePaths)
	}
	if len(allowed) == 0 {
		return EffectivePolicy{}, core.AuthDenied("write_paths_disallowed", "effective writePaths intersection with installation policy is empty")
	}

	eng, ok := inst.Engines[selected.Engine]
	if !ok {
		return EffectivePolicy{}, core.MissingCapability("engine_not_bound", fmt.Sprintf("engine %q has no approved installation binding", selected.Engine))
	}
	if len(eng.Command) == 0 {
		return EffectivePolicy{}, core.MissingCapability("engine_command_missing", fmt.Sprintf("engine %q has empty command binding", selected.Engine))
	}
	if inst.Routing == nil && m.Spec.Source == "local" && eng.NetworkPolicy != "" && eng.NetworkPolicy != "deny" && eng.ModelDestination != "local-only" && eng.ModelDestination != "private-lan" {
		return EffectivePolicy{}, core.AuthDenied("unapproved_egress", fmt.Sprintf("local source forbids unapproved external model destination %q", eng.ModelDestination))
	}

	checks := make(map[string]CheckBinding, len(selected.Checks))
	for _, alias := range selected.Checks {
		cb, exists := inst.Checks[alias]
		if !exists {
			return EffectivePolicy{}, core.MissingCapability("check_not_bound", fmt.Sprintf("check alias %q is not bound in installation config", alias))
		}
		if len(cb.Argv) == 0 {
			return EffectivePolicy{}, core.MissingCapability("check_command_empty", fmt.Sprintf("check alias %q has empty argv", alias))
		}
		checks[alias] = cb
	}
	// Union installation-level required checks so repository manifests cannot drop mandatory safety checks.
	for alias, cb := range inst.Checks {
		if cb.Required {
			checks[alias] = cb
		}
	}

	if selected.Authorization == "auto-confirmed" && !inst.AllowAutoConfirm {
		return EffectivePolicy{}, core.AuthDenied("auto_confirm_not_enabled", "auto-confirmed authorization requires explicit installation opt-in")
	}

	limits := minLimits(selected.Limits, inst.MaxLimits)
	if limits.TaskSeconds < 1 || limits.MaxAttempts < 1 || limits.MaxParallel < 1 {
		return EffectivePolicy{}, core.InvalidInput("invalid_effective_limits", "effective limits must remain positive")
	}

	return EffectivePolicy{
		Manifest:       m,
		Agent:          *selected,
		Engine:         eng,
		Checks:         checks,
		WritePaths:     allowed,
		ProtectedPaths: protected,
		Limits:         limits,
		TrustedActors:  slices.Clone(inst.TrustedActors),
	}, nil
}

func minLimits(a, b core.AgentLimits) core.AgentLimits {
	hasInstLimits := b.TaskSeconds > 0 || b.MaxAttempts > 0 || b.MaxParallel > 0 || b.MaxRevisions > 0
	minPos := func(x, y int) int {
		if y <= 0 {
			return x
		}
		if x <= 0 || y < x {
			return y
		}
		return x
	}
	minNonNeg := func(x, y int) int {
		if !hasInstLimits {
			return x
		}
		if y < 0 {
			return x
		}
		if y < x {
			return y
		}
		return x
	}
	return core.AgentLimits{
		TaskSeconds:  minPos(a.TaskSeconds, b.TaskSeconds),
		MaxAttempts:  minPos(a.MaxAttempts, b.MaxAttempts),
		MaxRevisions: minNonNeg(a.MaxRevisions, b.MaxRevisions),
		MaxParallel:  minPos(a.MaxParallel, b.MaxParallel),
	}
}
