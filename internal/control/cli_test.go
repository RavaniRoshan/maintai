package control

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RavaniRoshan/maintai/internal/core"
)

func TestCLIUnknownCommandAndGlobalJSONFlagPositions(t *testing.T) {
	t.Setenv("MAINTAINER_HOME", filepath.Join(t.TempDir(), "home"))

	var out, errBuf bytes.Buffer
	code := RunCLI(context.Background(), []string{"does-not-exist", "--json"}, &out, &errBuf)
	if code != core.ExitInvalidInput {
		t.Fatalf("expected ExitInvalidInput (%d), got %d", core.ExitInvalidInput, code)
	}
	var obj map[string]any
	if err := json.Unmarshal(out.Bytes(), &obj); err != nil {
		t.Fatalf("expected JSON error output on stdout, got %q (%v)", out.String(), err)
	}
	if errBuf.Len() != 0 {
		t.Fatalf("expected no stderr noise in --json error output, got %q", errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := RunCLI(context.Background(), []string{"help"}, &out, &errBuf); code != core.ExitOK || !strings.Contains(out.String(), "maintainer") {
		t.Fatalf("expected help output and exit 0, got code=%d out=%q", code, out.String())
	}
}

func TestCLIVersionFlag(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := RunCLI(context.Background(), []string{"--version", "--json"}, &out, &errBuf)
	if code != core.ExitOK {
		t.Fatalf("expected ExitOK for --version, got %d (out=%s err=%s)", code, out.String(), errBuf.String())
	}
	var payload map[string]string
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil || payload["version"] == "" || payload["os"] == "" || payload["arch"] == "" {
		t.Fatalf("expected version JSON with os/arch, got %q err=%v", out.String(), err)
	}
}

func TestCLIRoutingRegistryPreservesSingleEngineMode(t *testing.T) {
	t.Setenv("MAINTAINER_HOME", filepath.Join(t.TempDir(), "home"))
	var stdout, stderr bytes.Buffer
	if code := RunCLI(context.Background(), []string{"models", "list", "--json"}, &stdout, &stderr); code != core.ExitOK {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	var info struct {
		RoutingDigest string `json:"routingDigest"`
		Models        []any  `json:"models"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &info); err != nil || info.RoutingDigest != "" || info.Models == nil || len(info.Models) != 0 {
		t.Fatalf("unexpected registry: %s (%v)", stdout.String(), err)
	}
}
