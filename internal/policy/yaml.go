package policy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/RavaniRoshan/maintai/internal/core"
	"gopkg.in/yaml.v3"
)

const (
	// MaxYAMLBytes limits untrusted YAML declaration input size (§16).
	MaxYAMLBytes = 64 * 1024
	// MaxYAMLDepth limits YAML nesting depth to guard against recursive or deeply nested inputs.
	MaxYAMLDepth = 16
)

// ParseStrictYAML validates untrusted YAML bytes against §16 rules and converts to a JSON-compatible map.
func ParseStrictYAML(data []byte) (map[string]any, error) {
	if len(data) == 0 || len(bytes.TrimSpace(data)) == 0 {
		return nil, core.InvalidInput("empty_yaml", "YAML input is empty")
	}
	if len(data) > MaxYAMLBytes {
		return nil, core.InvalidInput("yaml_too_large", fmt.Sprintf("YAML input exceeds %d bytes", MaxYAMLBytes))
	}

	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		return nil, core.InvalidInput("yaml_syntax", fmt.Sprintf("invalid YAML: %v", err))
	}

	// Reject multiple YAML documents.
	var extra yaml.Node
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, core.InvalidInput("yaml_multi_doc", "YAML must contain exactly one document")
	}

	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, core.InvalidInput("yaml_root_mapping", "YAML root must be a single mapping")
	}

	if err := validateYAMLNode(doc.Content[0], 0); err != nil {
		return nil, err
	}

	var rawMap map[string]any
	if err := doc.Content[0].Decode(&rawMap); err != nil {
		return nil, core.InvalidInput("yaml_decode", fmt.Sprintf("failed to decode YAML mapping: %v", err))
	}
	return rawMap, nil
}

func validateYAMLNode(node *yaml.Node, depth int) error {
	if depth > MaxYAMLDepth {
		return core.InvalidInput("yaml_depth", fmt.Sprintf("YAML nesting exceeds maximum depth %d", MaxYAMLDepth))
	}
	if node.Kind == yaml.AliasNode {
		return core.InvalidInput("yaml_alias", "YAML aliases are forbidden")
	}
	if node.Anchor != "" {
		return core.InvalidInput("yaml_anchor", "YAML anchors are forbidden")
	}
	if !isAllowedYAMLTag(node.Tag) {
		return core.InvalidInput("yaml_custom_tag", fmt.Sprintf("disallowed YAML tag %q", node.Tag))
	}

	switch node.Kind {
	case yaml.MappingNode:
		seen := make(map[string]struct{}, len(node.Content)/2)
		for i := 0; i < len(node.Content); i += 2 {
			keyNode := node.Content[i]
			valNode := node.Content[i+1]
			if keyNode.Kind != yaml.ScalarNode || keyNode.Tag != "!!str" {
				return core.InvalidInput("yaml_non_string_key", "YAML mapping keys must be strings")
			}
			if keyNode.Anchor != "" {
				return core.InvalidInput("yaml_anchor", "YAML anchors are forbidden")
			}
			if _, exists := seen[keyNode.Value]; exists {
				return core.InvalidInput("yaml_duplicate_key", fmt.Sprintf("duplicate YAML key %q", keyNode.Value))
			}
			seen[keyNode.Value] = struct{}{}
			if err := validateYAMLNode(valNode, depth+1); err != nil {
				return err
			}
		}
	case yaml.SequenceNode:
		for _, item := range node.Content {
			if err := validateYAMLNode(item, depth+1); err != nil {
				return err
			}
		}
	case yaml.ScalarNode:
		// Scalar tag and anchor already verified.
	default:
		return core.InvalidInput("yaml_unsupported_node", fmt.Sprintf("unsupported YAML node kind %d", node.Kind))
	}
	return nil
}

func isAllowedYAMLTag(tag string) bool {
	switch tag {
	case "", "!!map", "!!seq", "!!str", "!!int", "!!float", "!!bool", "!!null", "!!timestamp":
		return true
	default:
		return false
	}
}

func strictJSONUnmarshal(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return core.InvalidInput("json_decode", fmt.Sprintf("invalid JSON: %v", err))
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return core.InvalidInput("json_trailing_data", "JSON input contains trailing data")
	}
	return nil
}

func trimErrorDetails(err error) string {
	return strings.ReplaceAll(err.Error(), "\n", "; ")
}
