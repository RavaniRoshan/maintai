package delivery

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/state"
)

func TestPRRevisionScopeExpansionAndClosureT12(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	clk := fixedClock{t: time.Date(2026, 12, 27, 14, 0, 0, 0, time.UTC)}
	st, err := state.OpenStore(ctx, filepath.Join(tmp, "state.db"), filepath.Join(tmp, "artifacts"), clk)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer st.Close()
	_ = st.UpsertRepository(ctx, state.RepositoryRecord{RepoID: "repo-1", RootPath: "/tmp/r"})

	grant := state.GrantRecord{
		GrantID: "g1", RepoID: "repo-1", CanonicalKey: "gh:142", Actor: "gh:shiva",
		SourceKind: "github", IssueSnapshot: "Fix orders", AllowedPaths: []string{"src/orders", "tests/orders"},
		Permissions: []string{"implement", "verify", "publish"}, MaxSeconds: 900, MaxAttempts: 3, MaxRevisions: 2,
		ExpiresAt: clk.Now().Add(time.Hour), Validity: core.GrantActive, PolicyRev: "1",
	}
	task := state.TaskRecord{
		TaskID: "t_142", CanonicalKey: "gh:142", RepoID: "repo-1", AgentName: "orders",
		SourceKind: "github", ObjectiveSnapshot: "Fix pagination", State: core.TaskInReview,
		GrantID: "g1", BaseRev: strings.Repeat("1", 40), Version: 1,
	}
	_, _, _ = st.CreateOrGetTaskWithGrant(ctx, task, grant)

	// 1. In-scope review feedback reuses the existing grant and schedules revision 1 (T12).
	dec1, err := EvaluatePRLifecycle(ctx, st, task, grant, PRLifecycleInput{
		PRStatus:       PRStatus{Number: 77, State: "open"},
		TrustedActors:  []string{"gh:shiva"},
		RevisionsUsed:  0,
		FeedbackActor:  "gh:shiva",
		RequestedPaths: []string{"src/orders/pagination.py"},
	})
	if err != nil || dec1.Action != RevisionProceed {
		t.Fatalf("expected RevisionProceed for in-scope revision, got %+v err=%v", dec1, err)
	}

	// 2. Scope expansion (e.g. schema migration in db/migrations) pauses for fresh human approval (T12).
	dec2, err := EvaluatePRLifecycle(ctx, st, task, grant, PRLifecycleInput{
		PRStatus:       PRStatus{Number: 77, State: "open"},
		TrustedActors:  []string{"gh:shiva"},
		RevisionsUsed:  1,
		FeedbackActor:  "gh:shiva",
		RequestedPaths: []string{"db/migrations/002_alter.sql"},
	})
	if err != nil || dec2.Action != RevisionAwaitApproval || dec2.NextTaskState != core.TaskWaiting {
		t.Fatalf("expected RevisionAwaitApproval -> waiting on scope expansion, got %+v err=%v", dec2, err)
	}

	// 3. Closed without merging transitions task to terminal without claiming successful repair (T12, §7).
	dec3, err := EvaluatePRLifecycle(ctx, st, task, grant, PRLifecycleInput{
		PRStatus: PRStatus{Number: 77, State: "closed", Merged: false},
	})
	if err != nil || dec3.Action != RevisionCloseUnmerged || dec3.NextTaskState != core.TaskTerminal {
		t.Fatalf("expected RevisionCloseUnmerged -> terminal, got %+v err=%v", dec3, err)
	}
}
