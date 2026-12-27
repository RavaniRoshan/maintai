//go:build integration

package e2e

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/engines"
	"github.com/RavaniRoshan/maintai/internal/policy"
	"github.com/RavaniRoshan/maintai/internal/runtime"
	"github.com/RavaniRoshan/maintai/internal/workspace"
)

func requireLiveOllamaModel(t *testing.T, model string) {
	t.Helper()
	if os.Getenv("MAINTAINER_LIVE_OLLAMA") == "0" {
		t.Skip("live Ollama qualification disabled by MAINTAINER_LIVE_OLLAMA=0")
	}
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap not available")
	}
	client := &http.Client{Timeout: 1500 * time.Millisecond}
	resp, err := client.Get("http://127.0.0.1:11434/api/tags")
	if err != nil {
		t.Skipf("local Ollama daemon unreachable on 127.0.0.1:11434: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Skipf("local Ollama /api/tags returned HTTP %d", resp.StatusCode)
	}
	raw, _ := io.ReadAll(resp.Body)
	var tags struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &tags); err != nil {
		t.Skipf("parse Ollama /api/tags: %v", err)
	}
	for _, m := range tags.Models {
		if m.Name == model {
			return
		}
	}
	t.Skipf("Ollama model %q not pulled locally", model)
}

func TestLiveOllamaAdapterV1OrdersPyV3AndHeldOutOracle(t *testing.T) {
	const modelName = "qwen2.5-coder:3b"
	requireLiveOllamaModel(t, modelName)

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	root := repoRoot(t)
	repoDir, _ := initGitCheckout(t, filepath.Join("tests", "testdata", "fixtures", "orders-py"))
	// Remove pre-existing bytecode/cache files so worktree copy is completely clean.
	_ = filepath.WalkDir(repoDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() && (d.Name() == "__pycache__" || d.Name() == ".pytest_cache") {
			_ = os.RemoveAll(p)
			return filepath.SkipDir
		}
		return nil
	})
	_ = os.MkdirAll(filepath.Join(repoDir, ".maintainer"), 0o755)
	manifest := `apiVersion: maintainer/v1
kind: Maintainer
metadata:
  name: orders
spec:
  mode: oneshot
  source: local
  agents:
    - name: orders
      engine: ollama-worker
      instructions: Repair order pagination with an independent regression test.
      writePaths: [src/orders, tests/orders]
      triggers: [manual]
      authorization: trusted
      checks: [unit-tests]
      limits:
        taskSeconds: 240
        maxAttempts: 2
        maxRevisions: 3
        maxParallel: 1
  verification:
    readyMinimum: V3
    allowDraft: true
  memory:
    observations: scoped
    skills: approved
`
	if err := os.WriteFile(filepath.Join(repoDir, ".maintainer", "maintainer.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatalf("write maintainer.yaml: %v", err)
	}
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@e", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@e")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("add", ".")
	git("commit", "-m", "add maintainer config")

	homeDir := t.TempDir()
	workerPath := filepath.Join(root, "examples", "adapters", "ollama-worker.py")
	instYAML := `version: 1
engines:
  ollama-worker:
    adapterType: executable
    command: ["python3", "` + workerPath + `"]
    sandbox: bwrap
    networkPolicy: allow-broker
    modelDestination: local-only
    endpointURL: "http://127.0.0.1:11434/api/tags"
    env:
      OLLAMA_HOST: "http://127.0.0.1:11434"
      OLLAMA_MODEL: "` + modelName + `"
checks:
  unit-tests:
    argv: ["pytest"]
    workdir: "."
    timeout: 60
    kind: pytest
allowedWritePaths:
  - src/orders
  - tests/orders
protectedPaths:
  - .git
  - .github/workflows
  - .maintainer
maxLimits:
  taskSeconds: 240
  maxAttempts: 2
  maxRevisions: 3
  maxParallel: 1
maxCostMicrosUSD: 10000
trustedActors:
  - "local:shiva"
`
	if err := os.WriteFile(filepath.Join(homeDir, "installation.yaml"), []byte(instYAML), 0o600); err != nil {
		t.Fatalf("write installation.yaml: %v", err)
	}

	svc, err := runtime.NewService(ctx, homeDir, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	if _, err := svc.Apply(ctx, repoDir, ""); err != nil {
		_ = svc.Close()
		t.Fatalf("Apply: %v", err)
	}
	issueBytes, err := os.ReadFile(filepath.Join(root, "tests", "testdata", "issues", "issue-142.md"))
	if err != nil {
		_ = svc.Close()
		t.Fatalf("read issue-142.md: %v", err)
	}

	started := time.Now()
	res, err := svc.Solve(ctx, runtime.SolveInput{
		RepoRoot:  repoDir,
		Actor:     "local:shiva",
		LocalText: string(issueBytes),
	})
	elapsed := time.Since(started)
	if err != nil {
		// Dump persisted evidence & tasks from state.db on failure for exact diagnostics.
		if dbDbg, dErr := sql.Open("sqlite", filepath.Join(homeDir, "state.db")); dErr == nil {
			rows, _ := dbDbg.QueryContext(ctx, `SELECT evidence_json, grade, disposition FROM evidence ORDER BY created_at DESC LIMIT 3`)
			if rows != nil {
				for rows.Next() {
					var ej, g, d string
					_ = rows.Scan(&ej, &g, &d)
					t.Logf("persisted evidence (%s/%s): %s", g, d, ej)
				}
				_ = rows.Close()
			}
			_ = dbDbg.Close()
		}
		_ = svc.Close()
		t.Fatalf("Solve via live Ollama failed after %v: %v", elapsed, err)
	}
	_ = svc.Close()

	db, err := sql.Open("sqlite", filepath.Join(homeDir, "state.db"))
	if err != nil {
		t.Fatalf("open sqlite db: %v", err)
	}
	defer db.Close()
	var inTok, outTok, usedSec int
	if qErr := db.QueryRowContext(ctx,
		`SELECT input_tokens, output_tokens, used_seconds FROM ledger WHERE run_id = ? AND kind = 'adapter'`,
		res.RunID,
	).Scan(&inTok, &outTok, &usedSec); qErr != nil {
		t.Fatalf("query persisted token ledger for run %s: %v", res.RunID, qErr)
	}

	evBytes, _ := os.ReadFile(res.Bundle.EvidencePath)
	t.Logf("Live Ollama Solve elapsed=%s usedSec=%d grade=%s disposition=%s inputTokens=%d outputTokens=%d baseWitness=%s candidateWitness=%s suiteIntact=%v",
		elapsed.Round(time.Millisecond), usedSec, res.Evidence.Grade, res.Evidence.Disposition,
		inTok, outTok,
		res.Evidence.BaseWitness, res.Evidence.CandidateWitness, res.Evidence.SuiteIntact)

	if inTok <= 0 || outTok <= 0 {
		t.Fatalf("expected non-zero persisted Ollama token counts, got in=%d out=%d", inTok, outTok)
	}
	if res.Evidence.Grade != core.GradeV3 || res.Evidence.Disposition != core.DispositionReady {
		patchBytes, _ := os.ReadFile(res.Bundle.PatchPath)
		t.Fatalf("expected live Ollama repair to pass independent V3 counterfactual verification, got grade=%s disposition=%s evidence=%s patch=\n%s",
			res.Evidence.Grade, res.Evidence.Disposition, string(evBytes), string(patchBytes))
	}

	// Verify the live LLM-generated patch against the held-out B01 external oracle (never shown to the model).
	oracleCheckDir, _ := initGitCheckout(t, filepath.Join("tests", "testdata", "fixtures", "orders-py"))
	applyCmd := exec.Command("git", "-C", oracleCheckDir, "apply", res.Bundle.PatchPath)
	if out, err := applyCmd.CombinedOutput(); err != nil {
		t.Fatalf("git apply live Ollama patch.diff failed: %v\n%s", err, out)
	}
	oracleCmd := exec.Command("pytest", "-q", filepath.Join(root, "tests", "testdata", "oracles", "orders-py", "test_oracle_pagination.py"))
	oracleCmd.Dir = oracleCheckDir
	oracleCmd.Env = append(os.Environ(), "PYTHONPATH=src")
	if out, err := oracleCmd.CombinedOutput(); err != nil {
		t.Fatalf("held-out B01 oracle failed on live Ollama patch: %v\n%s", err, out)
	}
}

func TestLiveCodexCLIWithOllamaInBwrap(t *testing.T) {
	const modelName = "qwen2.5-coder:3b"
	requireLiveOllamaModel(t, modelName)
	codexBin, err := exec.LookPath("codex")
	if err != nil {
		t.Skip("codex CLI not installed")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	repoDir, base := initGitCheckout(t, filepath.Join("tests", "testdata", "fixtures", "orders-py"))
	ws, err := workspace.PrepareSandboxWorkspace(ctx, t.TempDir(), repoDir, base, "r_codex_live")
	if err != nil {
		t.Fatalf("PrepareSandboxWorkspace: %v", err)
	}
	defer ws.Cleanup()

	val, err := policy.NewEmbeddedValidator()
	if err != nil {
		t.Fatalf("NewEmbeddedValidator: %v", err)
	}
	adapter := engines.NewCodexAdapter(val)
	binding := policy.EngineBinding{
		AdapterType:      "codex",
		Command:          []string{codexBin},
		Sandbox:          "bwrap",
		NetworkPolicy:    "allow-broker",
		ModelDestination: "local-only",
		LocalProvider:    "ollama",
		Model:            modelName,
		EndpointURL:      "http://127.0.0.1:11434/api/tags",
	}

	if err := runtime.CheckModelEndpoint(ctx, binding); err != nil {
		t.Fatalf("CheckModelEndpoint failed for local Ollama: %v", err)
	}
	caps, err := adapter.Probe(ctx, binding)
	if err != nil || !caps.SupportsCancellation {
		t.Fatalf("CodexAdapter.Probe failed: caps=%+v err=%v", caps, err)
	}

	started := time.Now()
	res, err := adapter.Execute(ctx, binding, ws, core.AdapterRequest{
		Version:     1,
		TaskID:      "t_codex_live",
		RunID:       "r_codex_live",
		Base:        base,
		Mode:        core.ModeInvestigate,
		WritePaths:  []string{},
		Objective:   "Read src/orders/pagination.py and reply with a concise one-sentence root cause summary.",
		ContextRefs: []string{},
		Limits:      core.AdapterLimits{RemainingSeconds: 180, RemainingAttempts: 1, MaxOutputBytes: 65536},
	})
	elapsed := time.Since(started)
	if err != nil {
		t.Fatalf("CodexAdapter.Execute with live Ollama in bwrap failed (%s): err=%v stderr=%s", elapsed, err, res.Stderr)
	}
	if strings.Contains(res.Stderr, "configured to ask a human for approval") {
		t.Fatalf("unexpected non-interactive approval warning on stderr: %s", res.Stderr)
	}
	if res.Usage == nil || res.Usage.InputTokens <= 0 || res.Usage.OutputTokens <= 0 {
		t.Fatalf("expected non-zero Codex+Ollama token usage, got %+v events=%+v", res.Usage, res.Events)
	}
	t.Logf("Live CodexAdapter+Ollama in bwrap elapsed=%s outcome=%s inputTokens=%d outputTokens=%d summary=%q",
		elapsed.Round(time.Millisecond), res.TerminalOutcome, res.Usage.InputTokens, res.Usage.OutputTokens, res.Summary)
}
