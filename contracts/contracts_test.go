package contracts_test

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RavaniRoshan/maintai/contracts"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"gopkg.in/yaml.v3"
)

func compileEmbeddedSchemas(t *testing.T) map[string]*jsonschema.Schema {
	t.Helper()
	names := []string{
		"maintainer.schema.json",
		"request.schema.json",
		"event.schema.json",
		"evidence.schema.json",
	}
	out := make(map[string]*jsonschema.Schema, len(names))
	for _, name := range names {
		raw, err := fs.ReadFile(contracts.FS, name)
		if err != nil {
			t.Fatalf("read embedded schema %s: %v", name, err)
		}
		var doc any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("unmarshal schema %s: %v", name, err)
		}
		c := jsonschema.NewCompiler()
		if err := c.AddResource(name, doc); err != nil {
			t.Fatalf("AddResource %s: %v", name, err)
		}
		s, err := c.Compile(name)
		if err != nil {
			t.Fatalf("Compile %s: %v", name, err)
		}
		out[name] = s
	}
	return out
}

func TestEmbeddedSchemasValidateExamplesAndRejectBadPayloads(t *testing.T) {
	schemas := compileEmbeddedSchemas(t)
	examplesDir := filepath.Join("..", "examples")

	for _, yf := range []string{"connected.yaml", "disconnected.yaml"} {
		raw, err := os.ReadFile(filepath.Join(examplesDir, yf))
		if err != nil {
			t.Fatalf("read %s: %v", yf, err)
		}
		var doc any
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("yaml %s: %v", yf, err)
		}
		if err := schemas["maintainer.schema.json"].Validate(doc); err != nil {
			t.Fatalf("schema rejected valid %s: %v", yf, err)
		}
	}

	reqRaw, err := os.ReadFile(filepath.Join(examplesDir, "request.json"))
	if err != nil {
		t.Fatalf("read request.json: %v", err)
	}
	var reqDoc map[string]any
	if err := json.Unmarshal(reqRaw, &reqDoc); err != nil {
		t.Fatalf("unmarshal request.json: %v", err)
	}
	if err := schemas["request.schema.json"].Validate(reqDoc); err != nil {
		t.Fatalf("request.schema rejected valid request.json: %v", err)
	}
	// Negative: investigate mode must reject non-empty writePaths.
	badReq := map[string]any{
		"version":     1,
		"taskId":      "t_1",
		"runId":       "r_1",
		"base":        reqDoc["base"],
		"mode":        "investigate",
		"writePaths":  []any{"src/orders"},
		"objective":   "Inspect",
		"contextRefs": []any{"issue-1"},
		"limits":      reqDoc["limits"],
	}
	if err := schemas["request.schema.json"].Validate(badReq); err == nil {
		t.Fatal("expected request.schema to reject writePaths in investigate mode")
	}

	evRaw, err := os.ReadFile(filepath.Join(examplesDir, "events.jsonl"))
	if err != nil {
		t.Fatalf("read events.jsonl: %v", err)
	}
	for i, line := range bytes.Split(bytes.TrimSpace(evRaw), []byte("\n")) {
		var evDoc any
		if err := json.Unmarshal(line, &evDoc); err != nil {
			t.Fatalf("event line %d JSON: %v", i+1, err)
		}
		if err := schemas["event.schema.json"].Validate(evDoc); err != nil {
			t.Fatalf("event.schema rejected line %d: %v", i+1, err)
		}
	}

	for _, ef := range []string{"ready.json", "draft.json"} {
		raw, err := os.ReadFile(filepath.Join(examplesDir, ef))
		if err != nil {
			t.Fatalf("read %s: %v", ef, err)
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("unmarshal %s: %v", ef, err)
		}
		if err := schemas["evidence.schema.json"].Validate(doc); err != nil {
			t.Fatalf("evidence.schema rejected valid %s: %v", ef, err)
		}
	}

	// Negative: ready disposition with grade V2 must fail schema validation.
	readyRaw, _ := os.ReadFile(filepath.Join(examplesDir, "ready.json"))
	var badEv map[string]any
	_ = json.Unmarshal(readyRaw, &badEv)
	badEv["grade"] = "V2"
	if err := schemas["evidence.schema.json"].Validate(badEv); err == nil {
		t.Fatal("expected evidence.schema to reject ready disposition with grade V2")
	}

	// Embedded FS must contain no unexpected non-schema docs.
	entries, err := fs.ReadDir(contracts.FS, ".")
	if err != nil || len(entries) != 4 {
		t.Fatalf("expected 4 embedded schema files, got %d err=%v", len(entries), err)
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".schema.json") {
			t.Fatalf("unexpected embedded asset: %s", e.Name())
		}
	}
}
