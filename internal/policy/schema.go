package policy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/RavaniRoshan/maintai/contracts"
	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Validator compiles and applies Draft 2020-12 JSON schemas plus semantic §16 rules.
type Validator struct {
	manifest *jsonschema.Schema
	request  *jsonschema.Schema
	event    *jsonschema.Schema
	evidence *jsonschema.Schema
}

// NewEmbeddedValidator builds a Validator from schemas compiled into the binary.
func NewEmbeddedValidator() (*Validator, error) {
	return newValidatorFromFS(contracts.FS, ".")
}

// NewValidatorFromDir builds a Validator by reading schema files from dir.
func NewValidatorFromDir(dir string) (*Validator, error) {
	return newValidatorFromFS(os.DirFS(dir), ".")
}

func newValidatorFromFS(fsys fs.FS, prefix string) (*Validator, error) {
	compile := func(name string) (*jsonschema.Schema, error) {
		p := name + ".schema.json"
		if prefix != "." && prefix != "" {
			p = filepath.ToSlash(filepath.Join(prefix, p))
		}
		raw, err := fs.ReadFile(fsys, p)
		if err != nil {
			return nil, fmt.Errorf("read schema %s: %w", p, err)
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("unmarshal schema %s: %w", p, err)
		}
		c := jsonschema.NewCompiler()
		c.DefaultDraft(jsonschema.Draft2020)
		url := "urn:maintainer:contracts:" + name + ".schema.json"
		if err := c.AddResource(url, doc); err != nil {
			return nil, fmt.Errorf("add schema resource %s: %w", p, err)
		}
		sch, err := c.Compile(url)
		if err != nil {
			return nil, fmt.Errorf("compile schema %s: %w", p, err)
		}
		return sch, nil
	}

	var v Validator
	var err error
	if v.manifest, err = compile("maintainer"); err != nil {
		return nil, err
	}
	if v.request, err = compile("request"); err != nil {
		return nil, err
	}
	if v.event, err = compile("event"); err != nil {
		return nil, err
	}
	if v.evidence, err = compile("evidence"); err != nil {
		return nil, err
	}
	return &v, nil
}

// ParseManifest parses untrusted YAML bytes, validates against maintainer.schema.json, and runs §16 checks.
func (v *Validator) ParseManifest(data []byte) (core.Manifest, error) {
	rawMap, err := ParseStrictYAML(data)
	if err != nil {
		return core.Manifest{}, err
	}
	jsonBytes, err := json.Marshal(rawMap)
	if err != nil {
		return core.Manifest{}, core.InvalidInput("manifest_marshal", err.Error())
	}
	if err := validateJSONAgainstSchema(v.manifest, jsonBytes, "invalid_manifest"); err != nil {
		return core.Manifest{}, err
	}

	var manifest core.Manifest
	if err := strictJSONUnmarshal(jsonBytes, &manifest); err != nil {
		return core.Manifest{}, err
	}
	if err := ValidateManifestSemantics(manifest, DefaultProtectedPaths); err != nil {
		return core.Manifest{}, err
	}
	return manifest, nil
}

// ValidateManifestSemantics runs §16 semantic validation beyond structural JSON Schema checks.
func ValidateManifestSemantics(m core.Manifest, protected []string) error {
	seenAgents := make(map[string]struct{}, len(m.Spec.Agents))
	for _, agent := range m.Spec.Agents {
		if _, dup := seenAgents[agent.Name]; dup {
			return core.InvalidInput("duplicate_agent", fmt.Sprintf("duplicate agent name %q", agent.Name))
		}
		seenAgents[agent.Name] = struct{}{}

		if err := ValidateWritePaths(agent.WritePaths, protected); err != nil {
			return err
		}
		if agent.ScheduleUTC != "" {
			if err := ValidateCronUTC(agent.ScheduleUTC, DefaultMinCronIntervalMinutes); err != nil {
				return err
			}
		}
	}
	return nil
}

// ParseRequest parses and validates an AdapterRequest JSON document.
func (v *Validator) ParseRequest(data []byte) (core.AdapterRequest, error) {
	if err := validateJSONAgainstSchema(v.request, data, "invalid_request"); err != nil {
		return core.AdapterRequest{}, err
	}
	var req core.AdapterRequest
	if err := strictJSONUnmarshal(data, &req); err != nil {
		return core.AdapterRequest{}, err
	}
	for _, wp := range req.WritePaths {
		if err := ValidateRelativePath(wp); err != nil {
			return core.AdapterRequest{}, err
		}
	}
	return req, nil
}

// ValidateRequest validates an in-memory AdapterRequest struct against the schema.
func (v *Validator) ValidateRequest(req core.AdapterRequest) error {
	b, err := json.Marshal(req)
	if err != nil {
		return core.InvalidInput("invalid_request", err.Error())
	}
	_, err = v.ParseRequest(b)
	return err
}

// ParseEvent parses and validates one normalized AdapterEvent JSON line.
func (v *Validator) ParseEvent(data []byte) (core.AdapterEvent, error) {
	if err := validateJSONAgainstSchema(v.event, data, "invalid_event"); err != nil {
		return core.AdapterEvent{}, err
	}
	var ev core.AdapterEvent
	if err := strictJSONUnmarshal(data, &ev); err != nil {
		return core.AdapterEvent{}, err
	}
	return ev, nil
}

// ParseEvidence parses and validates a VerificationEvidence JSON document.
func (v *Validator) ParseEvidence(data []byte) (core.VerificationEvidence, error) {
	if err := validateJSONAgainstSchema(v.evidence, data, "invalid_evidence"); err != nil {
		return core.VerificationEvidence{}, err
	}
	var ev core.VerificationEvidence
	if err := strictJSONUnmarshal(data, &ev); err != nil {
		return core.VerificationEvidence{}, err
	}
	return ev, nil
}

// ValidateEvidence validates an in-memory VerificationEvidence struct against evidence.schema.json.
func (v *Validator) ValidateEvidence(ev core.VerificationEvidence) error {
	b, err := json.Marshal(ev)
	if err != nil {
		return core.InvalidInput("invalid_evidence", err.Error())
	}
	_, err = v.ParseEvidence(b)
	return err
}

func validateJSONAgainstSchema(sch *jsonschema.Schema, data []byte, code string) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return core.InvalidInput(code, "JSON input is empty")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return core.InvalidInput(code, fmt.Sprintf("malformed JSON: %v", err))
	}
	if err := dec.Decode(&struct{}{}); err != ioEOFError {
		return core.InvalidInput(code, "JSON contains trailing content")
	}
	if err := sch.Validate(doc); err != nil {
		return core.InvalidInput(code, fmt.Sprintf("schema validation failed: %s", trimErrorDetails(err)))
	}
	return nil
}

var ioEOFError = func() error {
	var v any
	return json.NewDecoder(bytes.NewReader(nil)).Decode(&v)
}()
