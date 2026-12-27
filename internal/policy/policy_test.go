package policy

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/RavaniRoshan/maintai/internal/core"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func extractFencedBlock(t *testing.T, mdPath, label string) string {
	t.Helper()
	raw, err := os.ReadFile(mdPath)
	if err != nil {
		t.Fatalf("read %s: %v", mdPath, err)
	}
	pattern := "(?ms)^`" + regexp.QuoteMeta(label) + "`\\n\\n```(?:yaml|jsonl?)\\n(.*?)\\n```$"
	re := regexp.MustCompile(pattern)
	matches := re.FindAllStringSubmatch(string(raw), -1)
	if len(matches) != 1 {
		t.Fatalf("expected 1 fenced block for %q in %s, got %d", label, mdPath, len(matches))
	}
	return matches[0][1]
}

func TestContractsMatchSpecification(t *testing.T) {
	root := repoRoot(t)
	schemasMD := filepath.Join(root, "docs", "spec", "07-schemas.md")
	for _, name := range []string{"maintainer", "request", "event", "evidence"} {
		rel := filepath.ToSlash(filepath.Join("contracts", name+".schema.json"))
		expected := extractFencedBlock(t, schemasMD, rel) + "\n"
		actualBytes, err := os.ReadFile(filepath.Join(root, "contracts", name+".schema.json"))
		if err != nil {
			t.Fatalf("read contract %s: %v", name, err)
		}
		if string(actualBytes) != expected {
			t.Fatalf("contract %s differs from docs/spec/07-schemas.md", rel)
		}
	}
}

func TestExamplesDirMatchesSpecification(t *testing.T) {
	root := repoRoot(t)
	examplesMD := filepath.Join(root, "docs", "spec", "06-examples.md")
	for _, rel := range []string{
		"examples/connected.yaml",
		"examples/disconnected.yaml",
		"examples/request.json",
		"examples/events.jsonl",
		"examples/ready.json",
		"examples/draft.json",
	} {
		expected := extractFencedBlock(t, examplesMD, rel) + "\n"
		actual, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		if string(actual) != expected {
			t.Fatalf("%s differs from docs/spec/06-examples.md", rel)
		}
	}
}

func TestExamplesValidateAgainstContracts(t *testing.T) {
	root := repoRoot(t)
	examplesMD := filepath.Join(root, "docs", "spec", "06-examples.md")

	v, err := NewValidatorFromDir(filepath.Join(root, "contracts"))
	if err != nil {
		t.Fatalf("NewValidatorFromDir: %v", err)
	}

	connectedYAML := extractFencedBlock(t, examplesMD, "examples/connected.yaml")
	disconnectedYAML := extractFencedBlock(t, examplesMD, "examples/disconnected.yaml")

	m1, err := v.ParseManifest([]byte(connectedYAML))
	if err != nil {
		t.Fatalf("connected.yaml failed: %v", err)
	}
	if m1.Metadata.Name != "orders" || m1.Spec.Mode != "daemon" {
		t.Fatalf("unexpected connected manifest: %+v", m1)
	}

	m2, err := v.ParseManifest([]byte(disconnectedYAML))
	if err != nil {
		t.Fatalf("disconnected.yaml failed: %v", err)
	}
	if m2.Spec.Mode != "oneshot" || m2.Spec.Source != "local" {
		t.Fatalf("unexpected disconnected manifest: %+v", m2)
	}

	reqJSON := extractFencedBlock(t, examplesMD, "examples/request.json")
	req, err := v.ParseRequest([]byte(reqJSON))
	if err != nil {
		t.Fatalf("request.json failed: %v", err)
	}

	readyJSON := extractFencedBlock(t, examplesMD, "examples/ready.json")
	readyEv, err := v.ParseEvidence([]byte(readyJSON))
	if err != nil {
		t.Fatalf("ready.json failed: %v", err)
	}
	if readyEv.Grade != core.GradeV3 || readyEv.Disposition != core.DispositionReady {
		t.Fatalf("unexpected ready evidence: %+v", readyEv)
	}

	draftJSON := extractFencedBlock(t, examplesMD, "examples/draft.json")
	if _, err := v.ParseEvidence([]byte(draftJSON)); err != nil {
		t.Fatalf("draft.json failed: %v", err)
	}

	eventsText := extractFencedBlock(t, examplesMD, "examples/events.jsonl")
	lines := strings.Split(strings.TrimSpace(eventsText), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 events, got %d", len(lines))
	}
	for i, line := range lines {
		ev, err := v.ParseEvent([]byte(line))
		if err != nil {
			t.Fatalf("event %d failed: %v", i+1, err)
		}
		if ev.TaskID != req.TaskID || ev.RunID != req.RunID || ev.Sequence != i+1 {
			t.Fatalf("event %d linkage mismatch: %+v", i+1, ev)
		}
	}
}

func TestStrictYAMLRejections(t *testing.T) {
	root := repoRoot(t)
	v, err := NewValidatorFromDir(filepath.Join(root, "contracts"))
	if err != nil {
		t.Fatalf("NewValidatorFromDir: %v", err)
	}
	examplesMD := filepath.Join(root, "docs", "spec", "06-examples.md")
	valid := extractFencedBlock(t, examplesMD, "examples/disconnected.yaml")

	tests := []struct {
		name string
		yaml string
	}{
		{
			name: "duplicate keys",
			yaml: strings.Replace(valid, "source: local", "source: local\n  source: local", 1),
		},
		{
			name: "anchors and aliases",
			yaml: strings.Replace(valid, "mode: oneshot", "mode: &m oneshot", 1) + "\n",
		},
		{
			name: "alias dereference",
			yaml: strings.Replace(valid, "instructions: Repair order pagination with regression tests.", "instructions: &instr Repair\n    extra: *instr", 1),
		},
		{
			name: "custom yaml tag",
			yaml: strings.Replace(valid, "mode: oneshot", "mode: !custom oneshot", 1),
		},
		{
			name: "multiple yaml documents",
			yaml: valid + "\n---\napiVersion: maintainer/v1\n",
		},
		{
			name: "unexpected top level field",
			yaml: valid + "\nprivileged: true\n",
		},
		{
			name: "unknown apiVersion",
			yaml: strings.Replace(valid, "apiVersion: maintainer/v1", "apiVersion: maintainer/v2", 1),
		},
		{
			name: "oversized yaml",
			yaml: valid + "\n# " + strings.Repeat("a", 70*1024),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := v.ParseManifest([]byte(tt.yaml)); err == nil {
				t.Fatalf("expected error for %s, got nil", tt.name)
			} else if code := core.ExitCodeOf(err); code != core.ExitInvalidInput {
				t.Fatalf("expected ExitInvalidInput (%d), got %d (%v)", core.ExitInvalidInput, code, err)
			}
		})
	}
}

func TestNegativeContractCases(t *testing.T) {
	root := repoRoot(t)
	v, err := NewValidatorFromDir(filepath.Join(root, "contracts"))
	if err != nil {
		t.Fatalf("NewValidatorFromDir: %v", err)
	}
	examplesMD := filepath.Join(root, "docs", "spec", "06-examples.md")
	connected := extractFencedBlock(t, examplesMD, "examples/connected.yaml")
	disconnected := extractFencedBlock(t, examplesMD, "examples/disconnected.yaml")
	readyJSON := extractFencedBlock(t, examplesMD, "examples/ready.json")
	draftJSON := extractFencedBlock(t, examplesMD, "examples/draft.json")
	reqJSON := extractFencedBlock(t, examplesMD, "examples/request.json")

	// Manifest negative cases
	badManifests := []struct {
		name string
		body string
	}{
		{"traversal writePath", strings.Replace(connected, "[src/orders, tests/orders]", "[../secrets]", 1)},
		{"zero maxAttempts", strings.Replace(connected, "maxAttempts: 3", "maxAttempts: 0", 1)},
		{"readyMinimum V2", strings.Replace(connected, "readyMinimum: V3", "readyMinimum: V2", 1)},
		{"local source with label trigger", strings.Replace(connected, "source: github", "source: local", 1)},
		{"oneshot with schedule trigger", strings.Replace(disconnected, "triggers: [manual]", "triggers: [schedule]\n      scheduleUTC: \"0 2 * * *\"", 1)},
		{"case colliding writePaths", strings.Replace(connected, "[src/orders, tests/orders]", "[src/orders, src/Orders]", 1)},
		{"protected .git writePath", strings.Replace(connected, "[src/orders, tests/orders]", "[.git/hooks]", 1)},
		{"protected .github/workflows writePath", strings.Replace(connected, "[src/orders, tests/orders]", "[.github/workflows]", 1)},
		{"invalid cron minute 60", strings.Replace(connected, "0 2 * * *", "60 2 * * *", 1)},
		{"cron step zero", strings.Replace(connected, "0 2 * * *", "*/0 2 * * *", 1)},
		{"cron below 5m minimum interval", strings.Replace(connected, "0 2 * * *", "* * * * *", 1)},
	}
	for _, tc := range badManifests {
		t.Run("manifest/"+tc.name, func(t *testing.T) {
			if _, err := v.ParseManifest([]byte(tc.body)); err == nil {
				t.Fatalf("expected manifest rejection for %s", tc.name)
			}
		})
	}

	// Request negative case: investigate with non-empty writePaths
	badReq := strings.Replace(reqJSON, `"implement"`, `"investigate"`, 1)
	if _, err := v.ParseRequest([]byte(badReq)); err == nil {
		t.Fatal("expected request rejection for investigate with non-empty writePaths")
	}

	// Evidence negative cases mirroring 08-validation.md
	badEvidences := []struct {
		name string
		body string
	}{
		{"draft as ready", strings.Replace(draftJSON, `"draft"`, `"ready"`, 1)},
		{"draft empty gaps", strings.Replace(draftJSON, `"Intermittent duplicate could not be reproduced. Unit suite passed. A production-like worker configuration is unavailable."`, "", 1)},
		{"ready baseWitness pass", strings.Replace(readyJSON, `"expected-failure"`, `"pass"`, 1)},
		{"ready candidateWitness fail", strings.Replace(readyJSON, `"candidateWitness": "pass"`, `"candidateWitness": "fail"`, 1)},
		{"ready suiteIntact false", strings.Replace(readyJSON, `"suiteIntact": true`, `"suiteIntact": false`, 1)},
		{"ready newFailures non-empty", strings.Replace(readyJSON, `"newFailures": []`, `"newFailures": ["test-broken"]`, 1)},
		{"ready grade V4 with integrationPassed false", strings.Replace(readyJSON, `"V3"`, `"V4"`, 1)},
	}
	for _, tc := range badEvidences {
		t.Run("evidence/"+tc.name, func(t *testing.T) {
			if _, err := v.ParseEvidence([]byte(tc.body)); err == nil {
				t.Fatalf("expected evidence rejection for %s", tc.name)
			}
		})
	}
}

func TestEffectivePolicyResolution(t *testing.T) {
	root := repoRoot(t)
	v, err := NewValidatorFromDir(filepath.Join(root, "contracts"))
	if err != nil {
		t.Fatalf("NewValidatorFromDir: %v", err)
	}
	examplesMD := filepath.Join(root, "docs", "spec", "06-examples.md")
	manifest, err := v.ParseManifest([]byte(extractFencedBlock(t, examplesMD, "examples/disconnected.yaml")))
	if err != nil {
		t.Fatalf("ParseManifest: %v", err)
	}

	inst := InstallationConfig{
		Version: 1,
		Engines: map[string]EngineBinding{
			"local-worker": {
				AdapterType:        "executable",
				Command:            []string{"/usr/bin/true"},
				Sandbox:            "bwrap",
				NetworkPolicy:      "deny",
				ModelDestination:   "local-only",
				AllowedEgressHosts: nil,
			},
		},
		Checks: map[string]CheckBinding{
			"orders-unit": {
				Argv:    []string{"pytest", "-q"},
				Workdir: ".",
				Timeout: 120,
			},
		},
		AllowedWritePaths: []string{"src/orders", "tests/orders"},
		ProtectedPaths:    []string{".git", ".github/workflows", ".maintainer"},
		MaxLimits: core.AgentLimits{
			TaskSeconds:  900,
			MaxAttempts:  2,
			MaxRevisions: 5,
			MaxParallel:  1,
		},
		TrustedActors: []string{"local:shiva"},
	}

	eff, err := ResolveEffectivePolicy(manifest, "orders", inst)
	if err != nil {
		t.Fatalf("ResolveEffectivePolicy: %v", err)
	}
	if eff.Limits.TaskSeconds != 900 || eff.Limits.MaxAttempts != 2 {
		t.Fatalf("expected tighter installation limits (900, 2), got %+v", eff.Limits)
	}
	if len(eff.WritePaths) != 2 {
		t.Fatalf("expected 2 writePaths, got %v", eff.WritePaths)
	}

	// Disallowed path intersection leaves empty writePaths -> fail
	instRestricted := inst
	instRestricted.AllowedWritePaths = []string{"docs"}
	if _, err := ResolveEffectivePolicy(manifest, "orders", instRestricted); err == nil {
		t.Fatal("expected error when installation allowedWritePaths does not permit agent writePaths")
	}

	// Missing check alias -> MissingCapability
	instMissingCheck := inst
	instMissingCheck.Checks = map[string]CheckBinding{}
	if _, err := ResolveEffectivePolicy(manifest, "orders", instMissingCheck); core.ExitCodeOf(err) != core.ExitMissingCapability {
		t.Fatalf("expected ExitMissingCapability, got %d (%v)", core.ExitCodeOf(err), err)
	}

	// Unconfigured installation MaxLimits (all zero) preserves manifest MaxRevisions=5
	instZeroLimits := inst
	instZeroLimits.MaxLimits = core.AgentLimits{}
	effZero, err := ResolveEffectivePolicy(manifest, "orders", instZeroLimits)
	if err != nil {
		t.Fatalf("ResolveEffectivePolicy with zero inst MaxLimits: %v", err)
	}
	if effZero.Limits.MaxRevisions != 5 {
		t.Fatalf("expected MaxRevisions preserved at 5 when installation MaxLimits unset, got %d", effZero.Limits.MaxRevisions)
	}
}

func TestEmbeddedValidatorLoadInstallationAndPathGuards(t *testing.T) {
	v, err := NewEmbeddedValidator()
	if err != nil {
		t.Fatalf("NewEmbeddedValidator: %v", err)
	}
	req := core.AdapterRequest{
		Version:     1,
		TaskID:      "t_1",
		RunID:       "r_1",
		Base:        strings.Repeat("a", 40),
		Mode:        core.ModeImplement,
		WritePaths:  []string{"src/orders"},
		Objective:   "Fix bug",
		ContextRefs: []string{"issue-1"},
		Limits:      core.AdapterLimits{RemainingSeconds: 60, RemainingAttempts: 1, MaxOutputBytes: 4096},
	}
	if err := v.ValidateRequest(req); err != nil {
		t.Fatalf("ValidateRequest valid failed: %v", err)
	}
	ev := core.VerificationEvidence{
		Version: 1, TaskID: "t_1", RunID: "r_1", Base: strings.Repeat("a", 40), CandidateTree: strings.Repeat("b", 40),
		EnvironmentRef: "bwrap", WitnessRef: "w1", BaseWitness: core.BaseExpectedFailure, CandidateWitness: core.CandidatePass,
		ExistingFailures: []string{}, NewFailures: []string{}, SuiteIntact: true, RequiredChecksPassed: true,
		Grade: core.GradeV3, Disposition: core.DispositionReady, Gaps: []string{},
	}
	if err := v.ValidateEvidence(ev); err != nil {
		t.Fatalf("ValidateEvidence valid failed: %v", err)
	}

	if !IsPathAllowed("src/orders/pagination.py", []string{"src/orders"}, DefaultProtectedPaths) {
		t.Fatal("expected src/orders/pagination.py allowed")
	}
	if IsPathAllowed(".git/config", []string{".git"}, DefaultProtectedPaths) || IsPathAllowed("../etc/passwd", []string{"src"}, DefaultProtectedPaths) {
		t.Fatal("expected protected/traversal paths denied")
	}

	instDir := t.TempDir()
	instPath := filepath.Join(instDir, "installation.yaml")
	_ = os.WriteFile(instPath, []byte("version: 1\nengines:\n  local:\n    adapterType: executable\n    command: [echo]\n    sandbox: bwrap\n    networkPolicy: deny\n    modelDestination: local-only\n"), 0o600)
	if cfg, err := LoadInstallation(instPath); err != nil || cfg.Version != 1 || len(cfg.ProtectedPaths) == 0 {
		t.Fatalf("LoadInstallation valid failed: %+v err=%v", cfg, err)
	}
	badPath := filepath.Join(instDir, "bad.yaml")
	_ = os.WriteFile(badPath, []byte("version: 2\nunknownKey: true\n"), 0o600)
	if _, err := LoadInstallation(badPath); core.ExitCodeOf(err) != core.ExitInvalidInput {
		t.Fatalf("expected ExitInvalidInput for bad installation config, got %d (%v)", core.ExitCodeOf(err), err)
	}
}
