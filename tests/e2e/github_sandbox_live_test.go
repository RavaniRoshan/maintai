//go:build integration

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/runtime"
)

func TestLiveGitHubAppSandboxPollSolveBranchPRAndOracle(t *testing.T) {
	if os.Getenv("MAINTAINER_LIVE_GITHUB") != "1" {
		t.Skip("set MAINTAINER_LIVE_GITHUB=1 with MAINTAINER_LIVE_GITHUB_REPO, MAINTAINER_GITHUB_APP_ID, and MAINTAINER_GITHUB_APP_KEY_FILE to run live GitHub App E2E")
	}
	repoSlug := strings.TrimSpace(os.Getenv("MAINTAINER_LIVE_GITHUB_REPO"))
	if repoSlug == "" {
		repoSlug = "RavaniRoshan/maintai-sandbox-orders"
	}
	appID := strings.TrimSpace(os.Getenv("MAINTAINER_GITHUB_APP_ID"))
	keyFile := strings.TrimSpace(os.Getenv("MAINTAINER_GITHUB_APP_KEY_FILE"))
	if appID == "" || keyFile == "" {
		t.Skip("MAINTAINER_GITHUB_APP_ID and MAINTAINER_GITHUB_APP_KEY_FILE must be set")
	}
	if _, err := exec.LookPath("gh"); err != nil {
		t.Skip("gh CLI unavailable for test fixture setup/cleanup")
	}
	requireLiveOllamaModel(t, "qwen2.5-coder:3b")

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()

	tmp := t.TempDir()
	checkoutDir := filepath.Join(tmp, "repo")
	cloneCmd := exec.CommandContext(ctx, "gh", "repo", "clone", repoSlug, checkoutDir, "--", "--branch", "main", "--single-branch")
	if out, err := cloneCmd.CombinedOutput(); err != nil {
		t.Fatalf("gh repo clone %s failed: %v\n%s", repoSlug, err, out)
	}
	// Ensure origin uses canonical HTTPS remote URL for parseGitHubSlug + x-access-token HTTPS push.
	setRemote := exec.CommandContext(ctx, "git", "-C", checkoutDir, "remote", "set-url", "origin", "https://github.com/"+repoSlug+".git")
	if out, err := setRemote.CombinedOutput(); err != nil {
		t.Fatalf("set-url origin: %v\n%s", err, out)
	}

	root := repoRoot(t)
	issueBody, err := os.ReadFile(filepath.Join(root, "tests", "testdata", "issues", "issue-142.md"))
	if err != nil {
		t.Fatalf("read issue-142.md: %v", err)
	}

	pollSince := time.Now().UTC().Add(-2 * time.Second)
	// Create a live issue in the sandbox repo with the trusted label `maintainer:fix`.
	createIssue := exec.CommandContext(ctx, "gh", "issue", "create",
		"--repo", repoSlug,
		"--title", "Final page of exact 100 orders drops the last record",
		"--body", strings.TrimSpace(strings.TrimPrefix(string(issueBody), "# Issue 142: Final page of exact 100 orders drops the last record")),
		"--label", "maintainer:fix",
	)
	issueOut, err := createIssue.CombinedOutput()
	if err != nil {
		t.Fatalf("gh issue create failed: %v\n%s", err, issueOut)
	}
	issueURL := strings.TrimSpace(string(issueOut))
	parts := strings.Split(strings.TrimRight(issueURL, "/"), "/")
	issueNum, convErr := strconv.Atoi(parts[len(parts)-1])
	if convErr != nil || issueNum <= 0 {
		t.Fatalf("unexpected gh issue URL %q", issueURL)
	}
	t.Logf("Created live sandbox issue #%d: %s", issueNum, issueURL)

	var createdBranch string
	var createdPRNum int
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		if createdPRNum > 0 {
			_ = exec.CommandContext(cleanupCtx, "gh", "pr", "close", strconv.Itoa(createdPRNum), "--repo", repoSlug, "--delete-branch", "--comment", "Closed automatically after Maintainer live GitHub App E2E verification.").Run()
		} else if createdBranch != "" {
			_ = exec.CommandContext(cleanupCtx, "gh", "api", "-X", "DELETE", fmt.Sprintf("/repos/%s/git/refs/heads/%s", repoSlug, createdBranch)).Run()
		}
		_ = exec.CommandContext(cleanupCtx, "gh", "issue", "close", strconv.Itoa(issueNum), "--repo", repoSlug, "--reason", "completed", "--comment", "Verified and cleaned up by Maintainer live GitHub App E2E.").Run()
	}()

	// Determine trusted GitHub actor login from gh CLI.
	whoOut, err := exec.CommandContext(ctx, "gh", "api", "/user", "--jq", ".login").CombinedOutput()
	if err != nil || strings.TrimSpace(string(whoOut)) == "" {
		t.Fatalf("resolve gh login: %v (%s)", err, whoOut)
	}
	ghLogin := strings.TrimSpace(string(whoOut))

	homeDir := filepath.Join(tmp, "maint-home")
	_ = os.MkdirAll(homeDir, 0o700)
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
      OLLAMA_MODEL: "qwen2.5-coder:3b"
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
  - "local:` + ghLogin + `"
  - "gh:` + ghLogin + `"
`
	if err := os.WriteFile(filepath.Join(homeDir, "installation.yaml"), []byte(instYAML), 0o600); err != nil {
		t.Fatalf("write installation.yaml: %v", err)
	}

	t.Setenv("MAINTAINER_GITHUB_REPO", repoSlug)
	t.Setenv("GITHUB_TOKEN", "") // force App JWT -> installation token minting cleanly!
	t.Setenv("MAINTAINER_GITHUB_APP_ID", appID)
	t.Setenv("MAINTAINER_GITHUB_APP_KEY_FILE", keyFile)

	svc, err := runtime.NewService(ctx, homeDir, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	if _, err := svc.Apply(ctx, checkoutDir, ""); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	// Wait briefly for GitHub issue events API eventual consistency, then verify live PollGitHubOnce picks up the labeled issue.
	wantKey := fmt.Sprintf("github:%s#%d", repoSlug, issueNum)
	var polled bool
	pollDeadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(pollDeadline) {
		if _, pErr := svc.PollGitHubOnce(ctx, checkoutDir, repoSlug, pollSince); pErr != nil {
			t.Fatalf("PollGitHubOnce with GitHub App failed: %v", pErr)
		}
		st, sErr := svc.Status(ctx, checkoutDir)
		if sErr == nil {
			for _, tk := range st.Tasks {
				if tk.CanonicalKey == wantKey && tk.State == core.TaskAuthorized {
					polled = true
					break
				}
			}
		}
		if polled {
			break
		}
		time.Sleep(2 * time.Second)
	}
	if !polled {
		t.Fatalf("expected live PollGitHubOnce to ingest authorized labeled issue %s", wantKey)
	}

	// Solve the polled GitHub issue -> bwrap + live Ollama -> V3 -> guarded branch push + guarded PR creation!
	solveRes, err := svc.Solve(ctx, runtime.SolveInput{
		RepoRoot:   checkoutDir,
		Actor:      "local:" + ghLogin,
		BareTarget: strconv.Itoa(issueNum),
	})
	if err != nil {
		t.Fatalf("live GitHub App Solve #%d failed: %v", issueNum, err)
	}
	if solveRes.Evidence.Grade != core.GradeV3 || solveRes.Evidence.Disposition != core.DispositionReady {
		t.Fatalf("expected V3/ready on live sandbox repo, got %+v", solveRes.Evidence)
	}
	if solveRes.Task.State != core.TaskInReview || !strings.HasPrefix(solveRes.Task.RemoteMarker, "pr#") {
		t.Fatalf("expected task in-review with published pr# marker, got state=%s marker=%q", solveRes.Task.State, solveRes.Task.RemoteMarker)
	}
	createdPRNum, _ = strconv.Atoi(strings.TrimPrefix(solveRes.Task.RemoteMarker, "pr#"))

	var chk runtime.TaskCheckpoint
	if err := json.Unmarshal([]byte(solveRes.Task.CheckpointJSON), &chk); err != nil {
		t.Fatalf("parse checkpoint: %v", err)
	}
	createdBranch = chk.PRBranch
	t.Logf("Published live PR #%d (%s @ %s) via GitHub App on %s (grade=%s)", createdPRNum, createdBranch, chk.PRHead, repoSlug, solveRes.Evidence.Grade)

	// Verify exact remote PR state & RefreshReview via App installation token.
	revRes, err := svc.RefreshReview(ctx, solveRes.Task.TaskID)
	if err != nil || revRes.Task.State != core.TaskInReview {
		t.Fatalf("RefreshReview on live PR #%d failed: %+v err=%v", createdPRNum, revRes, err)
	}

	// Verify the actual remote GitHub PR branch freshly cloned passes both its suite and the held-out B01 oracle!
	verifyClone := filepath.Join(tmp, "verify-remote-pr")
	if out, err := exec.CommandContext(ctx, "gh", "repo", "clone", repoSlug, verifyClone, "--", "--branch", createdBranch, "--single-branch").CombinedOutput(); err != nil {
		t.Fatalf("clone remote PR branch %s failed: %v\n%s", createdBranch, err, out)
	}
	remoteHeadOut, err := exec.CommandContext(ctx, "git", "-C", verifyClone, "rev-parse", "HEAD").CombinedOutput()
	if err != nil || strings.TrimSpace(string(remoteHeadOut)) != chk.PRHead {
		t.Fatalf("remote branch HEAD %q != checkpoint PRHead %q (err=%v)", strings.TrimSpace(string(remoteHeadOut)), chk.PRHead, err)
	}
	oracleCmd := exec.CommandContext(ctx, "pytest", "-q", filepath.Join(root, "tests", "testdata", "oracles", "orders-py", "test_oracle_pagination.py"))
	oracleCmd.Dir = verifyClone
	oracleCmd.Env = append(os.Environ(), "PYTHONPATH=src")
	if out, err := oracleCmd.CombinedOutput(); err != nil {
		t.Fatalf("held-out B01 oracle failed on pushed GitHub PR branch %s: %v\n%s", createdBranch, err, out)
	}
}
