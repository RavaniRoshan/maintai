package evidence

import (
	"encoding/json"
	"regexp"
	"strings"
)

type goTestEvent struct {
	Action  string `json:"Action"`
	Package string `json:"Package"`
	Test    string `json:"Test"`
	Output  string `json:"Output"`
}

// ParseGoTestJSON parses `go test -json` event streams into per-test outcomes plus a setup/build failure indicator.
func ParseGoTestJSON(raw []byte) (map[string]TestOutcome, bool, error) {
	out := make(map[string]TestOutcome)
	outputs := make(map[string]*strings.Builder)
	hasSetupErr := false

	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.HasPrefix(line, "{") {
			if isGoSetupText(line) {
				hasSetupErr = true
			}
			continue
		}
		var ev goTestEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		if ev.Test == "" {
			if isGoSetupText(ev.Output) || ev.Action == "build-fail" {
				hasSetupErr = true
			}
			continue
		}
		id := ev.Package + "::" + ev.Test
		b, ok := outputs[id]
		if !ok {
			b = &strings.Builder{}
			outputs[id] = b
		}
		if ev.Output != "" {
			b.WriteString(ev.Output)
		}
		switch ev.Action {
		case "pass":
			out[id] = TestOutcome{ID: id, Status: "pass", Detail: b.String()}
		case "fail":
			detail := b.String()
			out[id] = TestOutcome{ID: id, Status: "fail", Detail: detail, IsSetup: isGoSetupText(detail)}
		case "skip":
			out[id] = TestOutcome{ID: id, Status: "skipped", Detail: b.String()}
		}
	}
	return out, hasSetupErr, nil
}

func isGoSetupText(s string) bool {
	lower := strings.ToLower(s)
	return strings.Contains(lower, "[build failed]") ||
		strings.Contains(lower, "[setup failed]") ||
		strings.Contains(lower, "cannot find package") ||
		strings.Contains(lower, "syntax error:")
}

var tapLineRe = regexp.MustCompile(`^(ok|not ok)\s+(\d+)\s*-\s*(.+)$`)

// ParseNodeTAP parses `node --test --test-reporter=tap` output into top-level test outcomes.
func ParseNodeTAP(raw []byte) (map[string]TestOutcome, bool, error) {
	out := make(map[string]TestOutcome)
	text := string(raw)
	hasSetupErr := isNodeSetupText(text)

	for _, line := range strings.Split(text, "\n") {
		// Top-level TAP results start at column 0 (indented lines are subtest details).
		if line == "" || strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		m := tapLineRe.FindStringSubmatch(strings.TrimSpace(line))
		if len(m) != 4 {
			continue
		}
		okStr, _, rest := m[1], m[2], strings.TrimSpace(m[3])
		name := rest
		skipped := false
		if idx := strings.Index(rest, " # "); idx >= 0 {
			dir := strings.ToUpper(strings.TrimSpace(rest[idx+3:]))
			name = strings.TrimSpace(rest[:idx])
			if strings.HasPrefix(dir, "SKIP") {
				skipped = true
			}
		}
		status := "pass"
		if skipped {
			status = "skipped"
		} else if okStr == "not ok" {
			status = "fail"
		}
		out[name] = TestOutcome{ID: name, Status: status, IsSetup: hasSetupErr}
	}
	return out, hasSetupErr, nil
}

func isNodeSetupText(s string) bool {
	lower := strings.ToLower(s)
	return strings.Contains(lower, "err_module_not_found") ||
		strings.Contains(lower, "cannot find module") ||
		strings.Contains(lower, "cannot find package") ||
		strings.Contains(lower, "syntaxerror:")
}

var goTestFuncRe = regexp.MustCompile(`func\s+(Test[A-Za-z0-9_]+)\s*\(`)

func extractGoWitnessRegex(patch string) string {
	matches := goTestFuncRe.FindAllStringSubmatch(patch, -1)
	if len(matches) == 0 {
		return ""
	}
	seen := map[string]struct{}{}
	var names []string
	for _, m := range matches {
		if _, ok := seen[m[1]]; !ok {
			seen[m[1]] = struct{}{}
			names = append(names, m[1])
		}
	}
	return "^(" + strings.Join(names, "|") + ")$"
}
