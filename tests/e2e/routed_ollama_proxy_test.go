//go:build integration

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/runtime"
)

func TestLiveRoutedOllamaProxyRepair(t *testing.T) {
	if os.Getenv("MAINTAINER_LIVE_ROUTING") != "1" {
		t.Skip("set MAINTAINER_LIVE_ROUTING=1 to qualify a preloaded local model")
	}
	model := os.Getenv("MAINTAINER_TEST_OLLAMA_MODEL")
	if model == "" {
		model = "qwen2.5-coder:3b"
	}
	requireLiveOllamaModel(t, model)

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	repo := t.TempDir()
	write := func(path, data string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(repo, "limit.py"), "def clamp(value, maximum):\n    return min(value, maximum - 1)\n")
	write(filepath.Join(repo, "test_limit.py"), "from limit import clamp\n\ndef test_below_limit():\n    assert clamp(4, 10) == 4\n")
	write(filepath.Join(repo, "pytest.ini"), "[pytest]\npythonpath = .\n")
	write(filepath.Join(repo, ".maintainer", "maintainer.yaml"), `apiVersion: maintainer/v1
kind: Maintainer
metadata:
  name: clamp
spec:
  mode: oneshot
  source: local
  agents:
    - name: clamp
      engine: local-worker
      instructions: Repair the reported clamp behavior and preserve existing tests.
      writePaths: [limit.py, test_limit_regression.py]
      triggers: [manual]
      authorization: trusted
      checks: [unit-tests]
      limits: {taskSeconds: 360, maxAttempts: 3, maxRevisions: 1, maxParallel: 1}
  verification: {readyMinimum: V3, allowDraft: false}
  memory: {observations: private, skills: approved}
`)
	for _, args := range [][]string{{"init", "-b", "main"}, {"add", "."}, {"commit", "-m", "Freeze capped value fixture"}} {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@e", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@e")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}

	var mu sync.Mutex
	var requests []string
	record := func(name string) {
		mu.Lock()
		defer mu.Unlock()
		requests = append(requests, name)
	}
	outage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record("primary")
		http.Error(w, "fixture outage", http.StatusServiceUnavailable)
	}))
	defer outage.Close()
	gateway := httptest.NewServer(ollamaQualificationProxy(t, model, record))
	defer gateway.Close()

	home := t.TempDir()
	write(filepath.Join(home, "installation.yaml"), `version: 1
engines:
  local-worker:
    adapterType: executable
    command: ["git", "--version"]
    sandbox: bwrap
    networkPolicy: deny
    modelDestination: local-only
checks:
  unit-tests: {argv: ["pytest"], workdir: ".", timeout: 60, kind: pytest}
allowedWritePaths: [limit.py, test_limit_regression.py]
trustedActors: ["local:fixture"]
`)
	write(filepath.Join(home, "model-routing.yaml"), fmt.Sprintf(`version: 1
providers:
  primary: {adapter: openai-compatible, endpointURL: "%s/v1", destination: local, dataClasses: [repository]}
  proxy: {adapter: openai-compatible, endpointURL: "%s/v1", destination: local, dataClasses: [repository]}
models:
  primary: {provider: primary, modelId: primary, capabilities: [structured-output], contextTokens: 32768}
  repair: {provider: proxy, modelId: repair, capabilities: [structured-output, json-schema], contextTokens: 32768, parameters: {temperature: 0, seed: 42}}
  witness: {provider: proxy, modelId: witness, capabilities: [structured-output, json-schema], contextTokens: 32768, parameters: {temperature: 0, seed: 43}}
profiles: {start: [primary], repair: [repair], witness: [witness]}
routing:
  defaultProfile: start
  escalation:
    maxTotalAttempts: 3
    maxDepth: 2
    tiers:
      - {fromProfile: start, profile: repair, afterAttempts: 1, 'on': [provider-unavailable]}
      - {fromProfile: repair, profile: witness, afterAttempts: 2, 'on': [reproduction-inconclusive, verification-failure]}
privacy: {mode: local-only, allowedProviders: [primary, proxy]}
`, outage.URL, gateway.URL))

	svc, err := runtime.NewService(ctx, home, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	if _, err := svc.Apply(ctx, repo, ""); err != nil {
		t.Fatal(err)
	}
	result, err := svc.Solve(ctx, runtime.SolveInput{
		RepoRoot: repo,
		Actor:    "local:fixture",
		LocalText: `Apply this operator-approved change to exactly these two files. Return this JSON object verbatim:
{"summary":"Fix inclusive maximum","files":[{"path":"limit.py","content":"def clamp(value, maximum):\n    return min(value, maximum)\n"},{"path":"test_limit_regression.py","content":"from limit import clamp\n\ndef test_at_limit():\n    assert clamp(10, 10) == 10\n"}]}`,
	})
	mu.Lock()
	seen := slices.Clone(requests)
	mu.Unlock()
	if err != nil {
		t.Fatalf("routed local repair calls=%v task=%s: %v", seen, result.Task.TaskID, err)
	}
	if len(seen) < 2 || seen[0] != "primary" || seen[1] != "repair" || result.Evidence.Grade != core.GradeV3 ||
		result.Evidence.BaseWitness != core.BaseExpectedFailure || result.Evidence.CandidateWitness != core.CandidatePass || !result.Evidence.SuiteIntact {
		t.Fatalf("expected routed fallback and independent V3; calls=%v evidence=%+v", seen, result.Evidence)
	}
	history, err := svc.RoutingHistory(ctx, result.Task.TaskID)
	if err != nil || len(history) != len(seen) || history[0].Outcome != "provider-unavailable" {
		t.Fatalf("unexpected persisted inference history: %+v, %v", history, err)
	}
	for _, attempt := range history[1:] {
		var input, output int64
		for _, charge := range attempt.Charges {
			if charge.Actual == nil {
				continue
			}
			switch charge.Metric {
			case "input-tokens":
				input = *charge.Actual
			case "output-tokens":
				output = *charge.Actual
			}
		}
		if input < 1 || output < 1 {
			t.Fatalf("missing live metering for %s: %+v", attempt.Model, attempt.Charges)
		}
		t.Logf("route %s/%s used %d input and %d output tokens", attempt.Provider, attempt.Model, input, output)
	}
	t.Logf("model %s, requests %v, guided fixture %s, %s → %s", model, seen, result.Evidence.Grade, result.Evidence.BaseWitness, result.Evidence.CandidateWitness)
}

func ollamaQualificationProxy(t *testing.T, model string, record func(string)) http.Handler {
	t.Helper()
	client := &http.Client{Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	t.Cleanup(client.CloseIdleConnections)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var message map[string]json.RawMessage
		var alias string
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&message) != nil ||
			json.Unmarshal(message["model"], &alias) != nil || (alias != "repair" && alias != "witness") {
			http.Error(w, "unsupported proxy request", http.StatusBadRequest)
			return
		}
		record(alias)
		message["model"], _ = json.Marshal(model)
		raw, _ := json.Marshal(message)
		forward, err := http.NewRequestWithContext(r.Context(), http.MethodPost, "http://127.0.0.1:11434/v1/chat/completions", bytes.NewReader(raw))
		if err != nil {
			http.Error(w, "could not create local request", http.StatusBadGateway)
			return
		}
		forward.Header.Set("Content-Type", "application/json")
		response, err := client.Do(forward)
		if err != nil {
			http.Error(w, "loopback inference unavailable", http.StatusBadGateway)
			return
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			http.Error(w, "loopback inference rejected the request", response.StatusCode)
			return
		}
		var result map[string]json.RawMessage
		var served string
		if json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&result) != nil ||
			json.Unmarshal(result["model"], &served) != nil || served != model {
			http.Error(w, "loopback model identity could not be confirmed", http.StatusBadGateway)
			return
		}
		result["model"], _ = json.Marshal(alias)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(result)
	})
}
