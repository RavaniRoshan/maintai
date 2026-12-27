package policy

import (
	"fmt"
	"os"

	"github.com/RavaniRoshan/maintai/internal/core"
	"gopkg.in/yaml.v3"
)

// InstallationConfig holds operator-owned bindings outside repository checkout (§15-16).
type InstallationConfig struct {
	Version           int                      `json:"version" yaml:"version"`
	Engines           map[string]EngineBinding `json:"engines" yaml:"engines"`
	Checks            map[string]CheckBinding  `json:"checks" yaml:"checks"`
	AllowedWritePaths []string                 `json:"allowedWritePaths" yaml:"allowedWritePaths"`
	ProtectedPaths    []string                 `json:"protectedPaths" yaml:"protectedPaths"`
	MaxLimits         core.AgentLimits         `json:"maxLimits" yaml:"maxLimits"`
	MaxCostMicrosUSD  int64                    `json:"maxCostMicrosUSD,omitempty" yaml:"maxCostMicrosUSD,omitempty"`
	TrustedActors     []string                 `json:"trustedActors" yaml:"trustedActors"`
	AllowAutoConfirm  bool                     `json:"allowAutoConfirm" yaml:"allowAutoConfirm"`
	AutoFixRules      []AutoFixRule            `json:"autoFixRules,omitempty" yaml:"autoFixRules,omitempty"`
	TestPathPrefixes  []string                 `json:"testPathPrefixes,omitempty" yaml:"testPathPrefixes,omitempty"`
}

// AutoFixRule defines machine-checkable deterministic eligibility for auto-confirmed agents (§16, R07).
type AutoFixRule struct {
	Name                string   `json:"name" yaml:"name"`
	AllowedPaths        []string `json:"allowedPaths" yaml:"allowedPaths"`
	RequiredLabels      []string `json:"requiredLabels,omitempty" yaml:"requiredLabels,omitempty"`
	RequireReproduction bool     `json:"requireReproduction" yaml:"requireReproduction"`
}

// EngineBinding resolves a logical engine name to an approved executable/sandbox profile.
type EngineBinding struct {
	AdapterType        string            `json:"adapterType" yaml:"adapterType"` // "executable", "codex"
	Command            []string          `json:"command" yaml:"command"`
	Sandbox            string            `json:"sandbox" yaml:"sandbox"` // "bwrap", "podman", "docker"
	Image              string            `json:"image,omitempty" yaml:"image,omitempty"`
	NetworkPolicy      string            `json:"networkPolicy" yaml:"networkPolicy"` // "deny", "allow-broker"
	ModelDestination   string            `json:"modelDestination" yaml:"modelDestination"`
	EndpointURL        string            `json:"endpointURL,omitempty" yaml:"endpointURL,omitempty"`
	AllowedEgressHosts []string          `json:"allowedEgressHosts,omitempty" yaml:"allowedEgressHosts,omitempty"`
	Env                map[string]string `json:"env,omitempty" yaml:"env,omitempty"`
}

// CheckBinding resolves a portable check alias to operator-approved argv and environment.
type CheckBinding struct {
	Argv        []string          `json:"argv" yaml:"argv"`
	Workdir     string            `json:"workdir" yaml:"workdir"`
	Env         map[string]string `json:"env,omitempty" yaml:"env,omitempty"`
	Timeout     int               `json:"timeout" yaml:"timeout"`
	Required    bool              `json:"required" yaml:"required"`
	Integration bool              `json:"integration,omitempty" yaml:"integration,omitempty"`
	Kind        string            `json:"kind,omitempty" yaml:"kind,omitempty"` // "pytest", "gotest", "generic"
}

// LoadInstallation parses an operator-owned installation YAML configuration safely.
func LoadInstallation(path string) (InstallationConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return InstallationConfig{}, core.MissingCapability("installation_config_missing", fmt.Sprintf("cannot read installation config %s: %v", path, err))
	}
	if _, err := ParseStrictYAML(data); err != nil {
		return InstallationConfig{}, err
	}
	var cfg InstallationConfig
	dec := yaml.NewDecoder(bytesNewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		return InstallationConfig{}, core.InvalidInput("invalid_installation_config", err.Error())
	}
	if cfg.Version != 1 {
		return InstallationConfig{}, core.InvalidInput("invalid_installation_version", fmt.Sprintf("unsupported installation config version %d", cfg.Version))
	}
	if len(cfg.ProtectedPaths) == 0 {
		cfg.ProtectedPaths = append([]string(nil), DefaultProtectedPaths...)
	}
	return cfg, nil
}
