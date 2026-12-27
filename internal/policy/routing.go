package policy

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/RavaniRoshan/maintai/contracts"
	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

type RoutingConfig struct {
	Version   int                        `json:"version"`
	Providers map[string]RoutingProvider `json:"providers"`
	Models    map[string]RoutingModel    `json:"models"`
	Profiles  map[string][]string        `json:"profiles"`
	Routing   RoutingRules               `json:"routing"`
	Privacy   RoutingPrivacy             `json:"privacy"`
	Scopes    []RoutingScope             `json:"scopes"`
	Budget    RoutingBudget              `json:"budget"`
	Digest    string                     `json:"-"`
}

type RoutingProvider struct {
	Adapter                string   `json:"adapter"`
	EndpointURL            string   `json:"endpointURL"`
	AuthRef                string   `json:"authRef"`
	Destination            string   `json:"destination"`
	DataClasses            []string `json:"dataClasses"`
	Regions                []string `json:"regions"`
	MaxConcurrentInference int64    `json:"maxConcurrentInference"`
}

type RoutingModel struct {
	Provider                   string         `json:"provider"`
	ModelID                    string         `json:"modelId"`
	Revision                   string         `json:"revision"`
	EngineBinding              string         `json:"engineBinding"`
	Capabilities               []string       `json:"capabilities"`
	ContextTokens              int64          `json:"contextTokens"`
	Reasoning                  map[string]any `json:"reasoning"`
	Pricing                    *RoutingPrice  `json:"pricingMicrosUSDPerMillionTokens"`
	EstimatedLocalComputeUnits int64          `json:"estimatedLocalComputeUnits"`
	ExpectedLatencyMs          int64          `json:"expectedLatencyMs"`
	MaxConcurrentInference     int64          `json:"maxConcurrentInference"`
	Enabled                    *bool          `json:"enabled"`
	RequiredHardware           []string       `json:"requiredHardware"`
	MinimumMemoryMiB           int64          `json:"minimumMemoryMiB"`
	RequireApproval            bool           `json:"requireApproval"`
	Parameters                 map[string]any `json:"parameters"`
}

type RoutingPrice struct {
	Input       int64  `json:"input"`
	Output      int64  `json:"output"`
	CachedInput *int64 `json:"cachedInput"`
}

type RoutingSelector struct {
	Repository                string   `json:"repository"`
	Maintainer                string   `json:"maintainer"`
	TaskType                  string   `json:"taskType"`
	Complexity                string   `json:"complexity"`
	Subsystem                 string   `json:"subsystem"`
	Language                  string   `json:"language"`
	PathPrefix                string   `json:"pathPrefix"`
	MinContextTokens          int64    `json:"minContextTokens"`
	RequiredCapabilities      []string `json:"requiredCapabilities"`
	Risk                      string   `json:"risk"`
	VerificationMinimum       string   `json:"verificationMinimum"`
	MinRemainingCostMicrosUSD int64    `json:"minRemainingCostMicrosUSD"`
}

type RoutingRule struct {
	Match   RoutingSelector `json:"match"`
	Profile string          `json:"profile"`
}

type RoutingTier struct {
	Profile         string          `json:"profile"`
	FromProfile     string          `json:"fromProfile"`
	AfterAttempts   int             `json:"afterAttempts"`
	On              []string        `json:"on"`
	Match           RoutingSelector `json:"match"`
	RequireApproval bool            `json:"requireApproval"`
}

type RoutingEscalation struct {
	MaxTotalAttempts int           `json:"maxTotalAttempts"`
	MaxDepth         int           `json:"maxDepth"`
	CooldownSeconds  int64         `json:"cooldownSeconds"`
	Tiers            []RoutingTier `json:"tiers"`
}

type HistoricalRanking struct {
	MinSamples int64    `json:"minSamples"`
	Profiles   []string `json:"profiles"`
}

type RoutingRules struct {
	HistoricalRanking *HistoricalRanking `json:"historicalRanking"`
	DefaultProfile    string             `json:"defaultProfile"`
	Rules             []RoutingRule      `json:"rules"`
	Escalation        *RoutingEscalation `json:"escalation"`
}

type RoutingPrivacy struct {
	Mode                 string   `json:"mode"`
	AllowedProviders     []string `json:"allowedProviders"`
	AllowedRegions       []string `json:"allowedRegions"`
	AllowCloud           bool     `json:"allowCloud"`
	AllowCloudEscalation bool     `json:"allowCloudEscalation"`
	scopedCloud          *bool
	scopedEscalation     *bool
}

type RoutingBudget struct {
	TaskCostMicrosUSD         int64  `json:"taskCostMicrosUSD"`
	IssueCostMicrosUSD        int64  `json:"issueCostMicrosUSD"`
	PullRequestCostMicrosUSD  int64  `json:"pullRequestCostMicrosUSD"`
	MaintainerCostMicrosUSD   int64  `json:"maintainerCostMicrosUSD"`
	InstallationCostMicrosUSD int64  `json:"installationCostMicrosUSD"`
	DailyCostMicrosUSD        int64  `json:"dailyCostMicrosUSD"`
	MonthlyCostMicrosUSD      int64  `json:"monthlyCostMicrosUSD"`
	TaskInputTokens           int64  `json:"taskInputTokens"`
	TaskOutputTokens          int64  `json:"taskOutputTokens"`
	TaskSeconds               int64  `json:"taskSeconds"`
	MaxConcurrentInference    int64  `json:"maxConcurrentInference"`
	TaskGPUSeconds            int64  `json:"taskGpuSeconds"`
	MaxGPUUtilizationPercent  int64  `json:"maxGpuUtilizationPercent"`
	TaskLocalComputeUnits     int64  `json:"taskLocalComputeUnits"`
	OnExhaustion              string `json:"onExhaustion"`
}

type RoutingScope struct {
	Repository string          `json:"repository"`
	Maintainer string          `json:"maintainer"`
	Privacy    *RoutingPrivacy `json:"privacy"`
	Budget     RoutingBudget   `json:"budget"`
}

var routingSchema = sync.OnceValues(func() (*jsonschema.Schema, error) {
	raw, err := contracts.FS.ReadFile("model-routing.schema.json")
	if err != nil {
		return nil, err
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	const id = "urn:maintainer:contracts:model-routing.schema.json"
	if err := c.AddResource(id, doc); err != nil {
		return nil, err
	}
	return c.Compile(id)
})

func ParseRouting(data []byte) (RoutingConfig, error) {
	var cfg RoutingConfig
	raw, err := ParseStrictYAML(data)
	if err != nil {
		return cfg, err
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return cfg, err
	}
	sch, err := routingSchema()
	if err != nil {
		return cfg, err
	}
	if err := validateJSONAgainstSchema(sch, encoded, "invalid_model_routing"); err != nil {
		return cfg, err
	}
	if err := strictJSONUnmarshal(encoded, &cfg); err != nil {
		return cfg, err
	}
	if scopes, ok := raw["scopes"].([]any); ok {
		for i, item := range scopes {
			scope, ok := item.(map[string]any)
			if !ok || cfg.Scopes[i].Privacy == nil {
				continue
			}
			p, ok := scope["privacy"].(map[string]any)
			if !ok {
				continue
			}
			if cloud, ok := p["allowCloud"].(bool); ok {
				cfg.Scopes[i].Privacy.scopedCloud = &cloud
			}
			if escalation, ok := p["allowCloudEscalation"].(bool); ok {
				cfg.Scopes[i].Privacy.scopedEscalation = &escalation
			}
		}
	}
	cfg.Digest = fmt.Sprintf("%x", sha256.Sum256(encoded))
	return cfg, cfg.validate()
}

func (c RoutingConfig) validate() error {
	invalid := func(message string) error { return core.InvalidInput("invalid_model_routing", message) }
	for name, provider := range c.Providers {
		u, err := url.Parse(provider.EndpointURL)
		if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return invalid("invalid endpoint for provider " + name)
		}
		ip := net.ParseIP(u.Hostname())
		if provider.Destination == "local" {
			if !ip.IsLoopback() || (u.Scheme != "http" && u.Scheme != "https") {
				return invalid("local provider requires an HTTP(S) numeric loopback endpoint")
			}
		} else if u.Scheme != "https" {
			return invalid("private and cloud providers require HTTPS")
		}
		if provider.AuthRef != "" && !strings.HasPrefix(provider.AuthRef, "secret:") {
			return invalid("provider authentication must use a secret reference")
		}
	}
	for _, m := range c.Models {
		if _, ok := c.Providers[m.Provider]; !ok {
			return invalid("unknown model provider")
		}
	}
	for _, models := range c.Profiles {
		for _, name := range models {
			if _, ok := c.Models[name]; !ok {
				return invalid("unknown model in profile")
			}
		}
	}
	for _, p := range c.privacyPolicies(RoutingFacts{}, true) {
		for _, name := range p.AllowedProviders {
			if _, ok := c.Providers[name]; !ok {
				return invalid("unknown allowed provider")
			}
		}
	}
	checkRule := func(profile string, match RoutingSelector) error {
		if _, ok := c.Profiles[profile]; !ok {
			return invalid("unknown route profile " + profile)
		}
		if match.PathPrefix != "" {
			return ValidateRelativePath(match.PathPrefix)
		}
		return nil
	}
	if err := checkRule(c.Routing.DefaultProfile, RoutingSelector{}); err != nil {
		return err
	}
	for _, r := range c.Routing.Rules {
		if err := checkRule(r.Profile, r.Match); err != nil {
			return err
		}
	}
	if rank := c.Routing.HistoricalRanking; rank != nil {
		for _, profile := range rank.Profiles {
			if err := checkRule(profile, RoutingSelector{}); err != nil {
				return err
			}
		}
	}
	if c.Routing.Escalation == nil {
		return nil
	}
	graph := map[string][]string{}
	for _, tier := range c.Routing.Escalation.Tiers {
		if err := checkRule(tier.Profile, tier.Match); err != nil {
			return err
		}
		if err := checkRule(tier.FromProfile, RoutingSelector{}); err != nil {
			return err
		}
		graph[tier.FromProfile] = append(graph[tier.FromProfile], tier.Profile)
	}
	active, done := map[string]bool{}, map[string]bool{}
	var visit func(string) bool
	visit = func(name string) bool {
		if active[name] {
			return false
		}
		if done[name] {
			return true
		}
		active[name] = true
		for _, next := range graph[name] {
			if !visit(next) {
				return false
			}
		}
		delete(active, name)
		done[name] = true
		return true
	}
	for name := range graph {
		if !visit(name) {
			return invalid("cyclic escalation profiles")
		}
	}
	return nil
}

type RoutingFacts struct {
	Repository, Maintainer, TaskType, Language, DataClass string
	Complexity, Subsystem, Risk, VerificationMinimum      string
	Paths, Capabilities                                   []string
	ContextTokens, RemainingCostMicrosUSD                 int64
	Disconnected, PrivateOnly                             bool
}

func (r RoutingSelector) Matches(f RoutingFacts) bool {
	for _, pair := range [][2]string{
		{r.Repository, f.Repository}, {r.Maintainer, f.Maintainer}, {r.TaskType, f.TaskType},
		{r.Language, f.Language}, {r.Complexity, f.Complexity}, {r.Subsystem, f.Subsystem}, {r.Risk, f.Risk},
	} {
		if pair[0] != "" && pair[0] != pair[1] {
			return false
		}
	}
	if r.VerificationMinimum != "" && (f.VerificationMinimum == "" || f.VerificationMinimum < r.VerificationMinimum) {
		return false
	}
	if r.MinContextTokens > f.ContextTokens || r.MinRemainingCostMicrosUSD > f.RemainingCostMicrosUSD {
		return false
	}
	for _, capability := range r.RequiredCapabilities {
		if !slices.Contains(f.Capabilities, capability) {
			return false
		}
	}
	if r.PathPrefix != "" {
		return slices.ContainsFunc(f.Paths, func(path string) bool { return path == r.PathPrefix || strings.HasPrefix(path, r.PathPrefix+"/") })
	}
	return true
}

func (c RoutingConfig) Profile(f RoutingFacts) string {
	profile, score := c.Routing.DefaultProfile, -1
	for _, rule := range c.Routing.Rules {
		specificity := 0
		if rule.Match.Repository != "" {
			specificity += 2
		}
		if rule.Match.Maintainer != "" {
			specificity++
		}
		if specificity > score && rule.Match.Matches(f) {
			profile, score = rule.Profile, specificity
		}
	}
	return profile
}

func (c RoutingConfig) privacyPolicies(f RoutingFacts, all bool) []RoutingPrivacy {
	policies := []RoutingPrivacy{c.Privacy}
	for _, s := range c.Scopes {
		if s.Privacy != nil && (all || s.Matches(f)) {
			scoped := *s.Privacy
			if scoped.scopedCloud == nil {
				scoped.AllowCloud = c.Privacy.AllowCloud
			}
			if scoped.scopedEscalation == nil {
				scoped.AllowCloudEscalation = c.Privacy.AllowCloudEscalation
			}
			policies = append(policies, scoped)
		}
	}
	return policies
}

func (s RoutingScope) Matches(f RoutingFacts) bool {
	return s.Repository == f.Repository && (s.Maintainer == "" || s.Maintainer == f.Maintainer)
}

type RouteDecision struct {
	Model           string            `json:"model"`
	Provider        string            `json:"provider"`
	Profile         string            `json:"profile"`
	Destination     string            `json:"destination"`
	Revision        string            `json:"revision,omitempty"`
	RequireApproval bool              `json:"requireApproval"`
	Filtered        map[string]string `json:"filtered,omitempty"`
}

func (c RoutingConfig) Choose(f RoutingFacts, pin, profile string, switching bool, excluded ...string) (RouteDecision, error) {
	if profile == "" {
		profile = c.Profile(f)
	}
	names := slices.Clone(c.Profiles[profile])
	if pin != "" {
		names = []string{pin}
	}
	if c.Privacy.Mode == "local-preferred" {
		slices.SortStableFunc(names, func(a, b string) int {
			local := func(name string) int {
				if c.Providers[c.Models[name].Provider].Destination == "local" {
					return 0
				}
				return 1
			}
			return local(a) - local(b)
		})
	}
	d := RouteDecision{Profile: profile, Filtered: map[string]string{}}
	for _, name := range names {
		if slices.Contains(excluded, name) {
			d.Filtered[name] = "previously-unavailable"
			continue
		}
		m, exists := c.Models[name]
		if !exists {
			d.Filtered[name] = "unknown-model"
			continue
		}
		p := c.Providers[m.Provider]
		if reason := c.rejection(f, m, p, switching); reason != "" {
			d.Filtered[name] = reason
			continue
		}
		d.Model, d.Provider, d.Destination, d.Revision = name, m.Provider, p.Destination, m.Revision
		d.RequireApproval = m.RequireApproval
		return d, nil
	}
	return d, core.MissingCapability("no_eligible_model", "no model meets the effective inference policy")
}

func (c RoutingConfig) rejection(f RoutingFacts, m RoutingModel, p RoutingProvider, switching bool) string {
	if m.Enabled != nil && !*m.Enabled {
		return "disabled"
	}
	if f.Disconnected && p.Destination != "local" || f.PrivateOnly && p.Destination == "cloud" {
		return "destination-denied"
	}
	for _, policy := range c.privacyPolicies(f, false) {
		if !slices.Contains(policy.AllowedProviders, m.Provider) {
			return "provider-denied"
		}
		switch policy.Mode {
		case "local-only":
			if p.Destination != "local" {
				return "destination-denied"
			}
		case "private-network-only":
			if p.Destination == "cloud" {
				return "destination-denied"
			}
		case "cloud-only":
			if p.Destination != "cloud" {
				return "destination-denied"
			}
		}
		if p.Destination == "cloud" && (!policy.AllowCloud || switching && !policy.AllowCloudEscalation) {
			return "cloud-approval-policy"
		}
		if len(policy.AllowedRegions) > 0 && (len(p.Regions) == 0 || slices.ContainsFunc(p.Regions, func(region string) bool { return !slices.Contains(policy.AllowedRegions, region) })) {
			return "region-denied"
		}
	}
	if !slices.Contains(p.DataClasses, f.DataClass) {
		return "data-class-denied"
	}
	if m.ContextTokens < f.ContextTokens {
		return "context-insufficient"
	}
	for _, cap := range f.Capabilities {
		if !slices.Contains(m.Capabilities, cap) {
			return "capability-insufficient"
		}
	}
	if p.Adapter != "openai-compatible" || m.EngineBinding != "" {
		return "binding-unqualified"
	}
	if len(m.RequiredHardware) > 0 || m.MinimumMemoryMiB > 0 {
		return "hardware-unqualified"
	}
	return ""
}
