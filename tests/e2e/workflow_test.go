//go:build integration

package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func TestBlackBoxCLIMaintenanceWorkflow(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap unavailable")
	}
	root := repoRoot(t)
	binPath := filepath.Join(t.TempDir(), "maintainer")

	buildCmd := exec.Command("go", "build", "-o", binPath, "./cmd/maintainer")
	buildCmd.Dir = root
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build maintainer CLI: %v\n%s", err, out)
	}

	// Copy orders-py into a fresh git repo
	repoDir := filepath.Join(t.TempDir(), "orders-checkout")
	src := filepath.Join(root, "tests", "testdata", "fixtures", "orders-py")
	if err := filepath.WalkDir(src, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, _ := filepath.Rel(src, p)
		dst := filepath.Join(repoDir, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	}); err != nil {
		t.Fatalf("copy repo: %v", err)
	}
	runGit := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@e", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@e")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-b", "main")
	runGit("add", ".")
	runGit("commit", "-m", "initial")

	homeDir := filepath.Join(t.TempDir(), "maintainer-home")
	_ = os.MkdirAll(homeDir, 0o700)
	adapterPath := filepath.Join(root, "tests", "testdata", "adapters", "fixture-agent.py")
	instYAML := `version: 1
engines:
  local-worker:
    adapterType: executable
    command: ["python3", "` + adapterPath + `"]
    sandbox: bwrap
    networkPolicy: deny
    modelDestination: local-only
    env:
      MAINTAINER_FIXTURE_MODE: "fix-orders"
checks:
  unit-tests:
    argv: ["pytest"]
    workdir: "."
    timeout: 60
    kind: pytest
allowedWritePaths:
  - src/orders
  - tests/orders
`
	if err := os.WriteFile(filepath.Join(homeDir, "installation.yaml"), []byte(instYAML), 0o600); err != nil {
		t.Fatalf("write installation.yaml: %v", err)
	}

	runCLI := func(args ...string) ([]byte, int) {
		cmd := exec.Command(binPath, args...)
		cmd.Dir = repoDir
		cmd.Env = append(os.Environ(), "MAINTAINER_HOME="+homeDir)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		code := 0
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else {
				t.Fatalf("exec %v: %v", args, err)
			}
		}
		return stdout.Bytes(), code
	}

	// 1. init --json
	out, code := runCLI("--json", "init")
	if code != 0 {
		t.Fatalf("init exit=%d out=%s", code, out)
	}
	var initObj map[string]any
	if err := json.Unmarshal(out, &initObj); err != nil {
		t.Fatalf("init --json invalid: %v (%s)", err, out)
	}

	// 2. validate --json
	if out, code := runCLI("validate", "--json"); code != 0 {
		t.Fatalf("validate exit=%d out=%s", code, out)
	}

	// 3. plan + apply
	planOut, code := runCLI("plan", "--json")
	if code != 0 {
		t.Fatalf("plan exit=%d out=%s", code, planOut)
	}
	var planObj struct {
		PlanID string `json:"planId"`
	}
	_ = json.Unmarshal(planOut, &planObj)

	if out, code := runCLI("apply", "--plan", planObj.PlanID, "--json"); code != 0 {
		t.Fatalf("apply exit=%d out=%s", code, out)
	}

	// 4. solve --file issue-142.md --json
	issuePath := filepath.Join(root, "tests", "testdata", "issues", "issue-142.md")
	solveOut, code := runCLI("solve", "--file", issuePath, "--json")
	if code != 0 {
		t.Fatalf("solve exit=%d out=%s", code, solveOut)
	}
	var solveObj struct {
		Task struct {
			TaskID string `json:"taskId"`
		} `json:"task"`
		Evidence struct {
			Grade       string `json:"grade"`
			Disposition string `json:"disposition"`
		} `json:"evidence"`
		Bundle struct {
			PatchPath  string `json:"patchPath"`
			ReportPath string `json:"reportPath"`
		} `json:"bundle"`
	}
	if err := json.Unmarshal(solveOut, &solveObj); err != nil {
		t.Fatalf("solve JSON parse: %v (%s)", err, solveOut)
	}
	if solveObj.Evidence.Grade != "V3" || solveObj.Evidence.Disposition != "ready" {
		t.Fatalf("expected V3 ready, got %+v", solveObj.Evidence)
	}
	patchBytes, err := os.ReadFile(solveObj.Bundle.PatchPath)
	if err != nil || !strings.Contains(string(patchBytes), "pagination.py") {
		t.Fatalf("invalid exported patch: %v", err)
	}

	// Verify exported patch passes the held-out B01 external oracle on a fresh checkout.
	oracleCheckDir := filepath.Join(t.TempDir(), "oracle-verify")
	if out, err := exec.Command("git", "clone", repoDir, oracleCheckDir).CombinedOutput(); err != nil {
		t.Fatalf("clone for oracle check: %v\n%s", err, out)
	}
	applyCmd := exec.Command("git", "-C", oracleCheckDir, "apply", solveObj.Bundle.PatchPath)
	if out, err := applyCmd.CombinedOutput(); err != nil {
		t.Fatalf("apply exported patch.diff: %v\n%s", err, out)
	}
	oracleCmd := exec.Command("pytest", "-q", filepath.Join(root, "tests", "testdata", "oracles", "orders-py", "test_oracle_pagination.py"))
	oracleCmd.Dir = oracleCheckDir
	oracleCmd.Env = append(os.Environ(), "PYTHONPATH=src")
	if out, err := oracleCmd.CombinedOutput(); err != nil {
		t.Fatalf("held-out B01 oracle failed on exported patch: %v\n%s", err, out)
	}

	// 5. status + logs
	if out, code := runCLI("status", "--json"); code != 0 || !strings.Contains(string(out), solveObj.Task.TaskID) {
		t.Fatalf("status exit=%d out=%s", code, out)
	}
	if out, code := runCLI("logs", solveObj.Task.TaskID, "--json"); code != 0 || !strings.Contains(string(out), "solve") {
		t.Fatalf("logs exit=%d out=%s", code, out)
	}

	// 6. Bare numeric target without --local rejected on local source (exit 2)
	if _, code := runCLI("solve", "142", "--json"); code != 2 {
		t.Fatalf("expected exit 2 for bare numeric solve on local source, got %d", code)
	}

	// Original checkout remains completely clean!
	gitStatus := exec.Command("git", "-C", repoDir, "status", "--porcelain")
	stOut, _ := gitStatus.Output()
	if strings.TrimSpace(string(stOut)) != "" {
		t.Fatalf("original checkout was modified: %q", string(stOut))
	}
}
