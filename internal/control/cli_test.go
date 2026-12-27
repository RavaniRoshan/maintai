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
