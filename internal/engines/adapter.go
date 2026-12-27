package engines

import (
	"context"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/policy"
	"github.com/RavaniRoshan/maintai/internal/workspace"
)

// AdapterCapabilities summarizes probed engine capabilities (§20).
type AdapterCapabilities struct {
	ProtocolVersion      int      `json:"protocolVersion"`
	Engine               string   `json:"engine"`
	SupportedModes       []string `json:"supportedModes"`
	SupportsCancellation bool     `json:"supportsCancellation"`
	SupportsMetering     bool     `json:"supportsMetering"`
}

// AdapterResult holds normalized stream events and extracted usage/outcome.
type AdapterResult struct {
	Events          []core.AdapterEvent
	TerminalOutcome string
	Summary         string
	Usage           *core.UsageData
	Stderr          string
}

// Adapter isolates engine-specific execution behind Adapter v1 contracts (§20, R24).
type Adapter interface {
	Probe(ctx context.Context, binding policy.EngineBinding) (AdapterCapabilities, error)
	Execute(ctx context.Context, binding policy.EngineBinding, ws *workspace.SandboxWorkspace, req core.AdapterRequest) (AdapterResult, error)
}
