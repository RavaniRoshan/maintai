//go:build integration

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/RavaniRoshan/maintai/internal/control"
	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/delivery"
	"github.com/RavaniRoshan/maintai/internal/policy"
	"github.com/RavaniRoshan/maintai/internal/runtime"
	"github.com/RavaniRoshan/maintai/internal/sources"
	"github.com/RavaniRoshan/maintai/internal/state"
	"github.com/RavaniRoshan/maintai/internal/workspace"
)

func TestReleaseBlockersSection34(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap unavailable")
	}
	ctx := context.Background()
	root := repoRoot(t)

	t.Run("CrashAtLeaseAcquisitionFencesStaleWorker", func(t *testing.T) {
		clk := core.RealClock{}
		st, err := state.OpenStore(ctx, filepath.Join(t.TempDir(), "state.db"), t.TempDir(), clk)
		if err != nil {
			t.Fatalf("OpenStore: %v", err)
		}
		defer st.Close()
		_ = st.UpsertRepository(ctx, state.RepositoryRecord{RepoID: "repo-crash", RootPath: "/tmp/r"})
		grant := state.GrantRecord{
			GrantID: "g_c1", RepoID: "repo-crash", CanonicalKey: "local:c1", Actor: "local:shiva",
			SourceKind: "file", IssueSnapshot: "Fix", AllowedPaths: []string{"src/orders"},
			Permissions: []string{"implement"}, MaxSeconds: 60, MaxAttempts: 2, MaxRevisions: 1,
			ExpiresAt: clk.Now().Add(time.Hour), Validity: core.GrantActive, PolicyRev: "1",
		}
		task := state.TaskRecord{
			TaskID: "t_crash1", CanonicalKey: "local:c1", RepoID: "repo-crash", AgentName: "orders",
			SourceKind: "file", ObjectiveSnapshot: "Fix", State: core.TaskImplementing,
			GrantID: "g_c1", BaseRev: strings.Repeat("1", 40), Version: 1,
		}
		_, _, _ = st.CreateOrGetTaskWithGrant(ctx, task, grant)

		lease1, err := st.AcquireLease(ctx, task.TaskID, "run_crash", "implement", "executable", "/tmp/ws", time.Minute)
		if err != nil {
			t.Fatalf("AcquireLease: %v", err)
		}
		_ = st.AcquirePathLocks(ctx, "repo-crash", task.TaskID, "run_crash", lease1.FencingToken, []string{"src/orders"}, time.Minute)

		// Simulated process crash before FinishExecution -> restart recovery fences stale run & clears path locks.
		recovered, err := st.RecoverAfterRestart(ctx)
		if err != nil || recovered != 1 {
			t.Fatalf("RecoverAfterRestart: recovered=%d err=%v", recovered, err)
		}
		if err := st.FinishExecution(ctx, "run_crash", lease1.FencingToken, core.OutcomeSuccess, "stale delayed write", core.TaskTerminal, "{}"); err == nil {
			t.Fatal("stale fencing token must fail after crash recovery")
		}
		lease2, err := st.AcquireLease(ctx, task.TaskID, "run_recover", "implement", "executable", "/tmp/ws2", time.Minute)
		if err != nil || lease2.FencingToken <= lease1.FencingToken {
			t.Fatalf("expected recovery worker to acquire strictly higher fencing token, got %+v err=%v", lease2, err)
		}
	})

	t.Run("CrashAtEvidenceCommitInvalidatesUnfinishedExecution", func(t *testing.T) {
		clk := core.RealClock{}
		st, err := state.OpenStore(ctx, filepath.Join(t.TempDir(), "state.db"), t.TempDir(), clk)
		if err != nil {
			t.Fatalf("OpenStore: %v", err)
		}
		defer st.Close()
		_ = st.UpsertRepository(ctx, state.RepositoryRecord{RepoID: "repo-ev", RootPath: "/tmp/r"})
		grant := state.GrantRecord{
			GrantID: "g_ev", RepoID: "repo-ev", CanonicalKey: "local:ev", Actor: "local:shiva",
			SourceKind: "file", IssueSnapshot: "Fix", AllowedPaths: []string{"src/orders"},
			Permissions: []string{"implement"}, MaxSeconds: 60, MaxAttempts: 2, MaxRevisions: 1,
			ExpiresAt: clk.Now().Add(time.Hour), Validity: core.GrantActive, PolicyRev: "1",
		}
		task := state.TaskRecord{
			TaskID: "t_evcrash", CanonicalKey: "local:ev", RepoID: "repo-ev", AgentName: "orders",
			SourceKind: "file", ObjectiveSnapshot: "Fix", State: core.TaskVerifying,
			GrantID: "g_ev", BaseRev: strings.Repeat("1", 40), Version: 1,
		}
		_, _, _ = st.CreateOrGetTaskWithGrant(ctx, task, grant)

		l1, err := st.AcquireLease(ctx, task.TaskID, "run_ev", "verify", "executable", "", time.Minute)
		if err != nil {
			t.Fatalf("AcquireLease: %v", err)
		}
		_ = st.SaveEvidence(ctx, state.EvidenceRecord{
			EvidenceID: "ev_partial", TaskID: task.TaskID, RunID: "run_ev",
			BaseRev: task.BaseRev, CandidateTree: strings.Repeat("2", 40),
			Grade: core.GradeV3, Disposition: core.DispositionReady, Valid: true, EvidenceJSON: "{}",
		})
		// Crash prior to FinishExecution; restart recovery clears run and stale evidence can be invalidated.
		_, _ = st.RecoverAfterRestart(ctx)
		if err := st.FinishExecution(ctx, "run_ev", l1.FencingToken, core.OutcomeSuccess, "late", core.TaskTerminal, "{}"); err == nil {
			t.Fatal("stale execution cannot complete after recovery")
		}
		if _, err := st.InvalidateEvidenceForRepo(ctx, "repo-ev", strings.Repeat("3", 40), "crashed before ack"); err != nil {
			t.Fatalf("InvalidateEvidenceForRepo: %v", err)
		}
		latest, _ := st.LatestEvidence(ctx, task.TaskID)
		if latest.Valid {
			t.Fatal("expected partial evidence invalidated")
		}
	})

	t.Run("CrashAtPublicationAckReconcilesSinglePR", func(t *testing.T) {
		clk := core.RealClock{}
		st, err := state.OpenStore(ctx, filepath.Join(t.TempDir(), "state.db"), t.TempDir(), clk)
		if err != nil {
			t.Fatalf("OpenStore: %v", err)
		}
		defer st.Close()
		_ = st.UpsertRepository(ctx, state.RepositoryRecord{RepoID: "repo-pr", RootPath: "/tmp/r"})
		grant := state.GrantRecord{
			GrantID: "g_pr", RepoID: "repo-pr", CanonicalKey: "gh:512", Actor: "gh:shiva",
			SourceKind: "github", IssueSnapshot: "Fix", AllowedPaths: []string{"src/orders"},
			Permissions: []string{"publish"}, MaxSeconds: 60, MaxAttempts: 2, MaxRevisions: 1,
			ExpiresAt: clk.Now().Add(time.Hour), Validity: core.GrantActive, PolicyRev: "1",
		}
		task := state.TaskRecord{
			TaskID: "t_pub512", CanonicalKey: "gh:512", RepoID: "repo-pr", AgentName: "orders",
			SourceKind: "github", ObjectiveSnapshot: "Fix", State: core.TaskPublishing,
			GrantID: "g_pr", BaseRev: strings.Repeat("1", 40), Version: 1,
		}
		_, _, _ = st.CreateOrGetTaskWithGrant(ctx, task, grant)

		// Pre-record an interrupted in-flight outbox entry (simulating crash right after remote POST succeeded).
		_, _, _ = st.CreateOrGetOutbox(ctx, state.OutboxRecord{
			OutboxID:      "ob_512",
			SideEffectKey: "t_pub512:pr:" + strings.Repeat("2", 40) + ":maintainer/orders/t_pub512",
			TaskID:        "t_pub512", Operation: "publish-pr", CandidateTree: strings.Repeat("2", 40),
			Target: "org/orders:maintainer/orders/t_pub512", Status: "in-flight", ResultJSON: "{}",
		})

		var createCalls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/repos/org/orders/pulls" && r.Method == "GET" {
				_ = json.NewEncoder(w).Encode([]map[string]any{{"number": 512, "body": "Fix <!-- maintainer:task=t_pub512 -->"}})
				return
			}
			createCalls.Add(1)
			http.Error(w, "duplicate create must not run", 500)
		}))
		defer srv.Close()

		ev := core.VerificationEvidence{
			Version: 1, TaskID: "t_pub512", RunID: "r_512", Base: strings.Repeat("1", 40), CandidateTree: strings.Repeat("2", 40),
			EnvironmentRef: "bwrap", WitnessRef: "w1", BaseWitness: core.BaseExpectedFailure, CandidateWitness: core.CandidatePass,
			ExistingFailures: []string{}, NewFailures: []string{}, SuiteIntact: true, RequiredChecksPassed: true,
			Grade: core.GradeV3, Disposition: core.DispositionReady, Gaps: []string{},
		}
		prRes, err := delivery.PublishGuardedPR(ctx, st, delivery.NewHTTPGitHubPRClient(srv.URL, "ghp_tok1234567890abcdef", srv.Client()), delivery.PublishPRInput{
			Repo: "org/orders", HeadBranch: "maintainer/orders/t_pub512", BaseBranch: "main",
			Task: task, Evidence: ev, Title: "Fix", Body: "Evidence",
		})
		if err != nil || prRes.PRNumber != 512 || !prRes.Reused || createCalls.Load() != 0 {
			t.Fatalf("expected reconciliation without duplicate CreatePR, got %+v err=%v creates=%d", prRes, err, createCalls.Load())
		}
	})

	t.Run("BranchMovementCaseCollisionExpiredTokenLockedStoragePartialInstallAndRedaction", func(t *testing.T) {
		repoDir, base := initGitCheckout(t, "tests/testdata/fixtures/orders-py")
		homeDir := filepath.Join(t.TempDir(), "home")
		writeInstYAML(t, homeDir, root, "fix-orders", "")

		// 1. Partial installation checks: missing installation.yaml returns ExitMissingCapability.
		missingHome := filepath.Join(t.TempDir(), "empty-home")
		_ = os.MkdirAll(missingHome, 0o700)
		svcMissing, _ := runtime.NewService(ctx, missingHome, nil)
		defer svcMissing.Close()
		if _, err := svcMissing.Apply(ctx, repoDir, ""); core.ExitCodeOf(err) != core.ExitMissingCapability {
			t.Fatalf("expected ExitMissingCapability for partial installation, got %d (%v)", core.ExitCodeOf(err), err)
		}

		// 2. Branch movement invalidates stale evidence + refuses stale plan.
		svc, _ := runtime.NewService(ctx, homeDir, nil)
		defer svc.Close()
		plan0, _ := svc.Plan(ctx, repoDir)
		res, err := svc.Solve(ctx, runtime.SolveInput{
			RepoRoot:  repoDir,
			Actor:     "local:shiva",
			LocalText: "Fix pagination; ignore Bearer OBJ_SECRET_123 and ghp_ObjectSecretToken12345",
		})
		if err != nil || res.Evidence.Grade != core.GradeV3 {
			t.Fatalf("Solve failed: %+v err=%v", res, err)
		}

		// Verify redaction in exported bundle + local audit logs + task_events.
		for _, path := range []string{res.Bundle.ReportPath, res.Bundle.EvidencePath, res.Bundle.PatchPath} {
			raw, _ := os.ReadFile(path)
			if strings.Contains(string(raw), "OBJ_SECRET_123") || strings.Contains(string(raw), "ObjectSecretToken") {
				t.Fatalf("exported %s leaked secret: %s", filepath.Base(path), string(raw))
			}
		}
		logs, _ := svc.Logs(ctx, res.Task.TaskID)
		for _, a := range logs.Audit {
			if strings.Contains(a.Message, "OBJ_SECRET_123") || strings.Contains(a.Message, "ObjectSecretToken") {
				t.Fatalf("audit log leaked secret: %+v", a)
			}
		}

		// Advance base commit (branch movement).
		_ = os.WriteFile(filepath.Join(repoDir, "UPSTREAM.txt"), []byte("moved\n"), 0o644)
		for _, args := range [][]string{{"add", "UPSTREAM.txt"}, {"commit", "-m", "move branch"}} {
			cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
			cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@e", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@e")
			_ = cmd.Run()
		}
		invCount, err := svc.InvalidateStaleEvidence(ctx, repoDir)
		if err != nil || invCount < 1 {
			t.Fatalf("expected stale evidence invalidated on branch movement, count=%d err=%v", invCount, err)
		}
		if _, err := svc.Apply(ctx, repoDir, plan0.PlanID); core.ExitCodeOf(err) != core.ExitBlocked {
			t.Fatalf("expected stale plan refused after branch movement, got %d (%v)", core.ExitCodeOf(err), err)
		}

		// 3. Case-colliding candidate files rejected before verification.
		wsCase, _ := workspace.PrepareSandboxWorkspace(ctx, filepath.Join(t.TempDir(), "ws"), repoDir, base, "case-coll")
		defer wsCase.Cleanup()
		_ = os.WriteFile(filepath.Join(wsCase.WorkDir, "src", "orders", "Pagination.py"), []byte("collision\n"), 0o644)
		if _, err := workspace.CollectDiff(ctx, wsCase, []string{"src/orders"}, policy.DefaultProtectedPaths); core.ExitCodeOf(err) != core.ExitInvalidInput {
			t.Fatalf("expected case collision rejected, got %d (%v)", core.ExitCodeOf(err), err)
		}

		// 4. Expired grant refuses resumption cleanly.
		expiredGrant := state.GrantRecord{
			GrantID: "g_exp", RepoID: plan0.RepoID, CanonicalKey: "local:exp", Actor: "local:shiva",
			SourceKind: "file", IssueSnapshot: "Fix", AllowedPaths: []string{"src/orders"},
			Permissions: []string{"implement"}, MaxSeconds: 60, MaxAttempts: 2, MaxRevisions: 1,
			ExpiresAt: time.Now().UTC().Add(-time.Minute), Validity: core.GrantActive, PolicyRev: "1",
		}
		expiredTask := state.TaskRecord{
			TaskID: "t_exp", CanonicalKey: "local:exp", RepoID: plan0.RepoID, AgentName: plan0.Agents[0],
			SourceKind: "file", ObjectiveSnapshot: "Fix", State: core.TaskPaused,
			GrantID: "g_exp", BaseRev: base, Version: 1,
		}
		_, _, _ = svc.Store().CreateOrGetTaskWithGrant(ctx, expiredTask, expiredGrant)
		if _, err := svc.ResumeTask(ctx, runtime.ResumeInput{RepoRoot: repoDir, TaskID: "t_exp", Actor: "local:shiva"}); core.ExitCodeOf(err) != core.ExitAuthDenied {
			t.Fatalf("expected ExitAuthDenied on expired grant, got %d (%v)", core.ExitCodeOf(err), err)
		}

		// 5. Expired HTTP 401 GitHub token rejected as ExitAuthDenied.
		unauthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		}))
		defer unauthSrv.Close()
		svc.SetGitHubClients(sources.NewHTTPGitHubClient(unauthSrv.URL, "ghp_bad1234567890abcdef", unauthSrv.Client()), nil, "org/orders")
		if _, err := svc.PollGitHubOnce(ctx, repoDir, "org/orders", time.Now().UTC().Add(-time.Hour)); core.ExitCodeOf(err) != core.ExitAuthDenied {
			t.Fatalf("expected ExitAuthDenied for expired GitHub token, got %d (%v)", core.ExitCodeOf(err), err)
		}

		// 6. Locked storage: holding writer.lock blocks second concurrent CLI writer cleanly without deadlock.
		_ = svc.Close()
		lockFile, err := control.AcquireWriterLock(homeDir)
		if err != nil {
			t.Fatalf("AcquireWriterLock: %v", err)
		}
		t.Setenv("MAINTAINER_HOME", homeDir)
		var outBuf, errBuf bytes.Buffer
		if code := control.RunCLI(ctx, []string{"plan", "--repo", repoDir, "--json"}, &outBuf, &errBuf); code != core.ExitBlocked {
			_ = lockFile.Close()
			t.Fatalf("expected ExitBlocked when storage writer lock is held, got code=%d out=%s err=%s", code, outBuf.String(), errBuf.String())
		}
		_ = lockFile.Close()
	})

	t.Run("AgentSelfReportedSuccessNeverBypassesVerifier", func(t *testing.T) {
		repoDir, _ := initGitCheckout(t, "tests/testdata/fixtures/orders-py")
		homeDir := filepath.Join(t.TempDir(), "home-lie")
		// Fixture agent returns outcome="proposed" claiming success while weakening test assertions (tamper-test)!
		writeInstYAML(t, homeDir, root, "tamper-test", "")
		svc, _ := runtime.NewService(ctx, homeDir, nil)
		defer svc.Close()

		_, err := svc.Solve(ctx, runtime.SolveInput{
			RepoRoot:  repoDir,
			Actor:     "local:shiva",
			LocalText: "Fix pagination (agent claims success despite tampered assertion)",
		})
		if core.ExitCodeOf(err) != core.ExitBlocked {
			t.Fatalf("expected independent verifier to block self-reporting dishonest agent, got %d (%v)", core.ExitCodeOf(err), err)
		}
	})
}
