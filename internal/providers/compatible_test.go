package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/RavaniRoshan/maintai/internal/policy"
)

func TestCompatiblePinsModelAndRefusesRedirect(t *testing.T) {
	var escaped atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { escaped.Add(1) }))
	defer other.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Model     string `json:"model"`
			MaxTokens int64  `json:"max_tokens"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.Model != "operator-model" || payload.MaxTokens != 40 || r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected request: %s %+v %v", r.URL.Path, payload, err)
		}
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	_, err := Complete(context.Background(), policy.RoutingProvider{EndpointURL: server.URL + "/v1", Destination: "local"}, policy.RoutingModel{ModelID: "operator-model"}, "", "synthetic", 40)
	if err == nil || escaped.Load() != 0 {
		t.Fatalf("redirect err=%v escaped=%d", err, escaped.Load())
	}
}

func TestCompatibleParsesBoundedStructuredProposal(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"model":"operator-model","choices":[{"message":{"content":"{\"patch\":\"\",\"summary\":\"done\"}"}}],"usage":{"prompt_tokens":13,"completion_tokens":9}}`)
	}))
	defer server.Close()
	res, err := Complete(context.Background(), policy.RoutingProvider{EndpointURL: server.URL, Destination: "local"}, policy.RoutingModel{ModelID: "operator-model"}, "", "synthetic", 40)
	if err != nil || res.Summary != "done" || res.Usage == nil || res.Usage.InputTokens != 13 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestCompatibleAcceptsStructuredFileEdits(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"model":"local-model","choices":[{"message":{"content":"{\"files\":[{\"path\":\"src/value.go\",\"content\":\"package value\\n\"}],\"summary\":\"updated\"}"}}]}`)
	}))
	defer server.Close()
	res, err := Complete(context.Background(), policy.RoutingProvider{EndpointURL: server.URL, Destination: "local"}, policy.RoutingModel{ModelID: "local-model"}, "", "test-only", 100)
	if err != nil || len(res.Files) != 1 || res.Files[0].Path != "src/value.go" {
		t.Fatalf("proposal=%+v err=%v", res, err)
	}
}

func TestCompatibleSchemaPinsExactFileTargets(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			ResponseFormat struct {
				Schema struct {
					Definition json.RawMessage `json:"schema"`
				} `json:"json_schema"`
			} `json:"response_format"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		if !strings.Contains(string(request.ResponseFormat.Schema.Definition), `"enum":["calc.go","clamp_regression_test.go"]`) {
			t.Errorf("missing exact allowlist in the file path schema: %s", request.ResponseFormat.Schema.Definition)
		}
		fmt.Fprint(w, `{"model":"local","choices":[{"message":{"content":"{\"summary\":\"done\",\"files\":[]}"}}]}`)
	}))
	defer server.Close()
	binding := policy.RoutingProvider{EndpointURL: server.URL, Destination: "local"}
	model := policy.RoutingModel{ModelID: "local", Capabilities: []string{"json-schema"}}
	if _, err := CompleteScoped(context.Background(), binding, model, "", "test only", 100, []string{"calc.go", "clamp_regression_test.go"}); err != nil {
		t.Fatal(err)
	}
}
