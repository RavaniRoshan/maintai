package runtime

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/state"
)

func TestBudgetRaceAndUnknownCostCeilingT17(t *testing.T) {
	ctx := context.Background()
	homeDir := filepath.Join(t.TempDir(), "home")
	svc, err := NewService(ctx, homeDir, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	_ = svc.store.UpsertRepository(ctx, state.RepositoryRecord{RepoID: "r1", RootPath: "/tmp/r"})
	grant := state.GrantRecord{
		GrantID: "g1", RepoID: "r1", CanonicalKey: "local:budget", Actor: "local:shiva",
		SourceKind: "text", IssueSnapshot: "budget test", AllowedPaths: []string{"src"},
		Permissions: []string{"implement"}, MaxSeconds: 100, MaxAttempts: 5, MaxRevisions: 1,
		ExpiresAt: time.Now().UTC().Add(time.Hour), Validity: core.GrantActive, PolicyRev: "1",
	}
	task := state.TaskRecord{
		TaskID: "t_budget", CanonicalKey: "local:budget", RepoID: "r1", AgentName: "a1",
		SourceKind: "text", ObjectiveSnapshot: "budget", State: core.TaskAuthorized,
		GrantID: "g1", BaseRev: strings.Repeat("1", 40), Version: 1,
	}
	_, _, err = svc.store.CreateOrGetTaskWithGrant(ctx, task, grant)
	if err != nil {
		t.Fatalf("CreateOrGetTaskWithGrant: %v", err)
	}

	// Race two 60-second reservations against 100-second ceiling: only 1 may succeed.
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			runID := "run_" + string(rune('a'+idx))
			errs <- svc.store.ReserveBudget(ctx, "led_"+runID, "t_budget", runID, 60, 100, 1000)
		}(i)
	}
	wg.Wait()
	close(errs)

	successCount, limitCount := 0, 0
	for e := range errs {
		if e == nil {
			successCount++
		} else if core.ExitCodeOf(e) == core.ExitResourceLimit {
			limitCount++
		} else {
			t.Fatalf("unexpected error: %v", e)
		}
	}
	if successCount != 1 || limitCount != 1 {
		t.Fatalf("expected 1 success and 1 ResourceLimit under race, got ok=%d limit=%d", successCount, limitCount)
	}

	// Settle with unknown cost (nil) when hard ceiling MaxCostMicrosUSD=1000 is configured -> blocks next reserve!
	if err := svc.store.SettleReservation(ctx, "t_budget", "run_a", 10, 100, 50, nil); err != nil {
		t.Fatalf("SettleReservation: %v", err)
	}
	if err := svc.store.ReserveBudget(ctx, "led_next", "t_budget", "run_c", 10, 100, 1000); core.ExitCodeOf(err) != core.ExitResourceLimit {
		t.Fatalf("expected unknown cost to block further metered execution under hard ceiling, got %d (%v)", core.ExitCodeOf(err), err)
	}
}

func TestCoordinationPathOverlapBaseAdvanceAndRecoveryT16T18(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap unavailable")
	}
	ctx := context.Background()
	root := repoRoot(t)
	repoDir := initOrdersFixtureRepo(t)
	homeDir := filepath.Join(t.TempDir(), "home")
	writeTestInstallationConfig(t, homeDir, root, "fix-orders")

	svc, err := NewService(ctx, homeDir, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	rep, err := svc.Init(ctx, repoDir, "", false)
	if err != nil {
		t.Fatalf("Init: %v", err)
	}

	// Simulate an active path lock held by task A on src/orders.
	if err := svc.store.AcquirePathLocks(ctx, rep.RepoID, "t_other", "r_other", 1, []string{"src/orders"}, time.Minute); err != nil {
		t.Fatalf("AcquirePathLocks: %v", err)
	}

	// Concurrent solve overlapping src/orders must wait/block cleanly rather than colliding.
	_, err = svc.Solve(ctx, SolveInput{
		RepoRoot:  repoDir,
		Actor:     "local:shiva",
		LocalText: "Fix concurrent order page",
	})
	if core.ExitCodeOf(err) != core.ExitBlocked {
		t.Fatalf("expected ExitBlocked on path lock conflict, got %d (%v)", core.ExitCodeOf(err), err)
	}

	// Simulate service restart recovery freeing abandoned locks & stale leases (T18).
	recovered, err := svc.Recover(ctx)
	if err != nil {
		t.Fatalf("Recover: %v", err)
	}
	_ = recovered

	// Now solve succeeds cleanly once abandoned path locks were recovered!
	res, err := svc.Solve(ctx, SolveInput{
		RepoRoot:  repoDir,
		Actor:     "local:shiva",
		LocalText: "Fix concurrent order page",
	})
	if err != nil {
		t.Fatalf("Solve after recovery failed: %v", err)
	}

	// Advance repository HEAD -> CheckAndInvalidateStaleEvidence invalidates prior V3 evidence (T16).
	if err := os.WriteFile(filepath.Join(repoDir, "NEW_FILE.txt"), []byte("advance\n"), 0o644); err != nil {
		t.Fatalf("write NEW_FILE: %v", err)
	}
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@e", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@e")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("add", "NEW_FILE.txt")
	git("commit", "-m", "advance base")

	invalidated, err := svc.InvalidateStaleEvidence(ctx, repoDir)
	if err != nil || invalidated == 0 {
		t.Fatalf("expected stale evidence invalidated after base moved, got count=%d err=%v", invalidated, err)
	}
	evRec, err := svc.store.LatestEvidence(ctx, res.Task.TaskID)
	if err != nil || evRec.Valid || evRec.InvalidationReason == "" {
		t.Fatalf("expected evidence marked invalid after base move, got %+v err=%v", evRec, err)
	}

	// Global pause blocks Solve; ResumeAll clears it.
	if err := svc.PauseAll(ctx, "maintenance window"); err != nil {
		t.Fatalf("PauseAll: %v", err)
	}
	if _, err := svc.Solve(ctx, SolveInput{RepoRoot: repoDir, Actor: "local:shiva", LocalText: "blocked while paused"}); core.ExitCodeOf(err) != core.ExitBlocked {
		t.Fatalf("expected ExitBlocked while paused, got %d (%v)", core.ExitCodeOf(err), err)
	}
	if err := svc.ResumeAll(ctx); err != nil {
		t.Fatalf("ResumeAll: %v", err)
	}
}
