//go:build integration

package e2e

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/RavaniRoshan/maintai/internal/runtime"
)

// TestLiveHostedSyntheticProbe sends one synthetic request only after explicit
// opt-in and receives its credentials through a local file.
func TestLiveHostedSyntheticProbe(t *testing.T) {
	if os.Getenv("MAINTAINER_TEST_HOSTED") != "1" {
		t.Skip("set MAINTAINER_TEST_HOSTED=1 with a model ID and private token file")
	}
	model, secretPath := os.Getenv("MAINTAINER_TEST_HOSTED_MODEL"), os.Getenv("MAINTAINER_TEST_HOSTED_SECRET_FILE")
	if model == "" || secretPath == "" {
		t.Fatal("MAINTAINER_TEST_HOSTED_MODEL and MAINTAINER_TEST_HOSTED_SECRET_FILE are required")
	}
	endpoint := os.Getenv("MAINTAINER_TEST_HOSTED_ENDPOINT")
	if endpoint == "" {
		endpoint = "https://integrate.api.nvidia.com/v1"
	}
	info, err := os.Lstat(secretPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		t.Fatal("hosted token file must be a private regular file")
	}
	file, err := os.Open(secretPath)
	if err != nil {
		t.Fatal("could not open hosted token file")
	}
	token, err := io.ReadAll(io.LimitReader(file, 4097))
	_ = file.Close()
	if err != nil || len(token) == 0 || len(token) > 4096 {
		t.Fatal("hosted token file is missing or exceeds the credential limit")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "secrets"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "secrets", "hosted-probe"), token, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "installation.yaml"), []byte("version: 1\nengines: {}\nchecks: {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	caps := "structured-output"
	if os.Getenv("MAINTAINER_TEST_HOSTED_JSON_SCHEMA") == "1" {
		caps += ", json-schema"
	}
	revision := ""
	if value := os.Getenv("MAINTAINER_TEST_HOSTED_RESPONSE_MODEL"); value != "" {
		revision = fmt.Sprintf("    revision: %q\n", value)
	}
	config := fmt.Sprintf(`version: 1
providers:
  hosted:
    adapter: openai-compatible
    endpointURL: %q
    destination: cloud
    authRef: secret:hosted-probe
    dataClasses: [repository]
models:
  selected:
    provider: hosted
    modelId: %q
%s    contextTokens: 32768
    capabilities: [%s]
profiles: {probe: [selected]}
routing: {defaultProfile: probe}
privacy: {mode: cloud-only, allowedProviders: [hosted], allowCloud: true}
`, endpoint, model, revision, caps)
	if err := os.WriteFile(filepath.Join(dir, "model-routing.yaml"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	service, err := runtime.NewService(ctx, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	result, err := service.TestModel(ctx, "selected", "")
	if err != nil {
		t.Fatalf("hosted synthetic inference: %v", err)
	}
	if result.State != "available" || result.Usage == nil || result.Usage.InputTokens < 1 || result.Usage.OutputTokens < 1 {
		t.Fatalf("hosted endpoint did not report qualified usage: %+v", result)
	}
	t.Logf("hosted synthetic inference reported %d input and %d output tokens in %d ms",
		result.Usage.InputTokens, result.Usage.OutputTokens, result.DurationMilliseconds)
}
