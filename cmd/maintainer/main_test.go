package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunInProcessAndCompiledBinary(t *testing.T) {
	ctx := context.Background()
	t.Setenv("MAINTAINER_HOME", filepath.Join(t.TempDir(), "home"))

	var out, errBuf bytes.Buffer
	if code := run(ctx, []string{"--version", "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("in-process --version exit=%d out=%s err=%s", code, out.String(), errBuf.String())
	}
	var ver map[string]string
	if err := json.Unmarshal(out.Bytes(), &ver); err != nil || ver["version"] == "" {
		t.Fatalf("invalid version JSON %q: %v", out.String(), err)
	}

	out.Reset()
	errBuf.Reset()
	if code := run(ctx, []string{"--help"}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "maintainer") {
		t.Fatalf("--help failed code=%d out=%q", code, out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run(ctx, []string{"bad-cmd", "--json"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 on unknown subcommand, got %d", code)
	}

	// Build and run actual cmd/maintainer executable binary.
	bin := filepath.Join(t.TempDir(), "maintainer")
	build := exec.Command("go", "build", "-o", bin, ".")
	if bOut, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build cmd/maintainer: %v\n%s", err, bOut)
	}

	cmd := exec.Command(bin, "version", "--json")
	rawOut, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("compiled binary version failed: %v\n%s", err, rawOut)
	}
	if !strings.Contains(string(rawOut), `"goVersion"`) {
		t.Fatalf("unexpected compiled binary output: %s", rawOut)
	}

	kitDir := filepath.Join(t.TempDir(), "offline-kit")
	if bOut, err := exec.Command(bin, "bundle", "export", "--out", kitDir, "--json").CombinedOutput(); err != nil {
		t.Fatalf("binary bundle export failed: %v\n%s", err, bOut)
	}
	if bOut, err := exec.Command(bin, "bundle", "verify", "--from", kitDir, "--json").CombinedOutput(); err != nil || !strings.Contains(string(bOut), `"verified": true`) {
		t.Fatalf("binary bundle verify failed: %v\n%s", err, bOut)
	}
}
