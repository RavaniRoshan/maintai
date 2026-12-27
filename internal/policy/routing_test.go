package policy

import (
	"os"
	"regexp"
	"testing"
)

func TestRoutingSpecExamples(t *testing.T) {
	raw, err := os.ReadFile("../../docs/spec/06-examples.md")
	if err != nil {
		t.Fatal(err)
	}
	examples := regexp.MustCompile("(?s)`examples/routing/([^/]+)\\.yaml`\\n\\n```yaml\\n(.*?)\\n```").FindAllSubmatch(raw, -1)
	if len(examples) != 5 {
		t.Fatalf("found %d routing examples", len(examples))
	}
	for _, example := range examples {
		t.Run(string(example[1]), func(t *testing.T) {
			if _, err := ParseRouting(example[2]); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRoutingPolicyRefusesCloudEvenWhenPinned(t *testing.T) {
	cfg := RoutingConfig{
		Privacy:   RoutingPrivacy{Mode: "local-only", AllowedProviders: []string{"remote"}, AllowCloud: true},
		Providers: map[string]RoutingProvider{"remote": {Destination: "cloud", DataClasses: []string{"repository"}}},
		Models:    map[string]RoutingModel{"model": {Provider: "remote", ContextTokens: 2000}},
	}
	if _, err := cfg.Choose(RoutingFacts{DataClass: "repository"}, "model", "", false); err == nil {
		t.Fatal("local-only admitted pinned cloud inference")
	}
}
