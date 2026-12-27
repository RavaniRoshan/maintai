package state

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
)

type fixedClock struct {
	t time.Time
}

func (f *fixedClock) Now() time.Time { return f.t }

func TestStoreBootstrapMigrationsAndReopenCheckpoint(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "state.db")
	artDir := filepath.Join(tmp, "artifacts")
	clk := &fixedClock{t: time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)}

	st, err := OpenStore(ctx, dbPath, artDir, clk)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}

	fkOn, err := st.ForeignKeysEnabled(ctx)
	if err != nil || !fkOn {
		t.Fatalf("expected foreign_keys=ON, got %v (err=%v)", fkOn, err)
	}

	ver, err := st.SchemaVersion(ctx)
	if err != nil || ver < 1 {
		t.Fatalf("expected schema version >= 1, got %d (err=%v)", ver, err)
	}

	repo := RepositoryRecord{
		RepoID:       "repo-orders-1",
		RootPath:     "/tmp/orders",
		PolicyDigest: "sha256:abc",
	}
	if err := st.UpsertRepository(ctx, repo); err != nil {
		t.Fatalf("UpsertRepository: %v", err)
	}

	plan := PlanRecord{
		PlanID:       "plan-1",
		RepoID:       repo.RepoID,
		BaseRev:      strings.Repeat("1", 40),
		ConfigDigest: "sha256:cfg1",
		Generation:   1,
		PlanJSON:     `{"agents":["orders"]}`,
	}
	if err := st.SavePlan(ctx, plan); err != nil {
		t.Fatalf("SavePlan: %v", err)
	}

	appliedGen, err := st.ApplyPlan(ctx, plan.PlanID, 0, []AgentRecord{{
		RepoID:     repo.RepoID,
		Name:       "orders",
		ConfigJSON: `{"engine":"local-worker"}`,
	}})
	if err != nil {
		t.Fatalf("ApplyPlan: %v", err)
	}
	if appliedGen != 1 {
		t.Fatalf("expected generation 1, got %d", appliedGen)
	}

	// Re-applying identical plan is idempotent and preserves generation 1.
	appliedGen2, err := st.ApplyPlan(ctx, plan.PlanID, 1, []AgentRecord{{
		RepoID:     repo.RepoID,
		Name:       "orders",
		ConfigJSON: `{"engine":"local-worker"}`,
	}})
	if err != nil || appliedGen2 != 1 {
		t.Fatalf("idempotent ApplyPlan got gen=%d err=%v", appliedGen2, err)
	}

	// Stale expected generation for a *different* plan must fail.
	plan2 := PlanRecord{
		PlanID:       "plan-2",
		RepoID:       repo.RepoID,
		BaseRev:      strings.Repeat("2", 40),
		ConfigDigest: "sha256:cfg2",
		Generation:   2,
		PlanJSON:     `{"agents":["orders"]}`,
	}
	if err := st.SavePlan(ctx, plan2); err != nil {
		t.Fatalf("SavePlan2: %v", err)
	}
	if _, err := st.ApplyPlan(ctx, plan2.PlanID, 0, nil); err == nil {
		t.Fatal("expected stale expectedGeneration 0 to fail when active generation is 1")
	}

	grant := GrantRecord{
		GrantID:       "grant-1",
		RepoID:        repo.RepoID,
		CanonicalKey:  "local:issue-142",
		Actor:         "local:shiva",
		SourceKind:    "file",
		IssueSnapshot: "Pagination drops 100th record",
		AllowedPaths:  []string{"src/orders", "tests/orders"},
		Permissions:   []string{"implement", "verify", "export"},
		MaxSeconds:    1800,
		MaxAttempts:   3,
		MaxRevisions:  5,
		ExpiresAt:     clk.Now().Add(24 * time.Hour),
		Validity:      core.GrantActive,
		PolicyRev:     "1",
	}
	task := TaskRecord{
		TaskID:            "t_142",
		CanonicalKey:      "local:issue-142",
		RepoID:            repo.RepoID,
		AgentName:         "orders",
		SourceKind:        "file",
		ObjectiveSnapshot: "Fix pagination",
		State:             core.TaskAuthorized,
		GrantID:           grant.GrantID,
		BaseRev:           strings.Repeat("1", 40),
		Version:           1,
		CheckpointJSON:    `{"step":"investigated","notes":"repro pending"}`,
	}

	gotTask, created, err := st.CreateOrGetTaskWithGrant(ctx, task, grant)
	if err != nil || !created || gotTask.TaskID != "t_142" {
		t.Fatalf("CreateOrGetTaskWithGrant first: task=%+v created=%v err=%v", gotTask, created, err)
	}

	// Duplicate canonical nonterminal task returns existing task without creating a second one.
	dupTask := task
	dupTask.TaskID = "t_142_dup"
	gotDup, createdDup, err := st.CreateOrGetTaskWithGrant(ctx, dupTask, grant)
	if err != nil || createdDup || gotDup.TaskID != "t_142" {
		t.Fatalf("expected canonical dedup to return t_142, got task=%+v created=%v err=%v", gotDup, createdDup, err)
	}

	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// Reopen DB and verify checkpoint survives across restarts.
	st2, err := OpenStore(ctx, dbPath, artDir, clk)
	if err != nil {
		t.Fatalf("reopen OpenStore: %v", err)
	}
	defer st2.Close()

	reopened, err := st2.GetTask(ctx, "t_142")
	if err != nil {
		t.Fatalf("GetTask after reopen: %v", err)
	}
	if reopened.CheckpointJSON != `{"step":"investigated","notes":"repro pending"}` {
		t.Fatalf("unexpected checkpoint after reopen: %s", reopened.CheckpointJSON)
	}
}

func TestLeaseFencingOutboxAndRedactedAudit(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	clk := &fixedClock{t: time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)}

	st, err := OpenStore(ctx, filepath.Join(tmp, "state.db"), filepath.Join(tmp, "artifacts"), clk)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer st.Close()

	_ = st.UpsertRepository(ctx, RepositoryRecord{RepoID: "repo-1", RootPath: "/tmp/r", PolicyDigest: "d"})
	grant := GrantRecord{
		GrantID: "g1", RepoID: "repo-1", CanonicalKey: "local:1", Actor: "local:u",
		SourceKind: "text", IssueSnapshot: "bug", AllowedPaths: []string{"src"},
		Permissions: []string{"implement"}, MaxSeconds: 60, MaxAttempts: 2, MaxRevisions: 1,
		ExpiresAt: clk.Now().Add(time.Hour), Validity: core.GrantActive, PolicyRev: "1",
	}
	task := TaskRecord{
		TaskID: "t1", CanonicalKey: "local:1", RepoID: "repo-1", AgentName: "a1",
		SourceKind: "text", ObjectiveSnapshot: "fix", State: core.TaskAuthorized,
		GrantID: "g1", BaseRev: strings.Repeat("a", 40), Version: 1,
	}
	if _, _, err := st.CreateOrGetTaskWithGrant(ctx, task, grant); err != nil {
		t.Fatalf("CreateOrGetTaskWithGrant: %v", err)
	}

	lease1, err := st.AcquireLease(ctx, "t1", "run-1", "implement", "local-worker", "/tmp/wt1", 30*time.Second)
	if err != nil || lease1.FencingToken != 1 {
		t.Fatalf("AcquireLease 1: %+v err=%v", lease1, err)
	}

	// Competing lease while lease1 is active must fail.
	if _, err := st.AcquireLease(ctx, "t1", "run-2", "implement", "local-worker", "/tmp/wt2", 30*time.Second); err == nil {
		t.Fatal("expected competing lease acquisition to fail")
	}

	// Advance clock past lease expiry -> lease2 acquires token 2.
	clk.t = clk.t.Add(31 * time.Second)
	lease2, err := st.AcquireLease(ctx, "t1", "run-2", "implement", "local-worker", "/tmp/wt2", 30*time.Second)
	if err != nil || lease2.FencingToken != 2 {
		t.Fatalf("AcquireLease 2 after expiry: %+v err=%v", lease2, err)
	}

	// Stale token 1 must not be allowed to finish execution or mutate task state.
	if err := st.FinishExecution(ctx, "run-1", 1, core.OutcomeSuccess, "stale write", core.TaskVerifying, `{}`); err == nil {
		t.Fatal("expected stale fencing token 1 to be rejected")
	}
	if err := st.FinishExecution(ctx, "run-2", 2, core.OutcomeSuccess, "valid write", core.TaskVerifying, `{"step":"verified"}`); err != nil {
		t.Fatalf("FinishExecution with current token 2 failed: %v", err)
	}

	// Outbox idempotency by side_effect_key.
	rec1, inserted1, err := st.CreateOrGetOutbox(ctx, OutboxRecord{
		OutboxID:      "ob-1",
		SideEffectKey: "t1:export:tree123:local",
		TaskID:        "t1",
		Operation:     "export",
		CandidateTree: "tree123",
		Target:        "local",
		Status:        "pending",
	})
	if err != nil || !inserted1 || rec1.OutboxID != "ob-1" {
		t.Fatalf("first outbox: %+v inserted=%v err=%v", rec1, inserted1, err)
	}
	rec2, inserted2, err := st.CreateOrGetOutbox(ctx, OutboxRecord{
		OutboxID:      "ob-2",
		SideEffectKey: "t1:export:tree123:local",
		TaskID:        "t1",
		Operation:     "export",
		CandidateTree: "tree123",
		Target:        "local",
		Status:        "pending",
	})
	if err != nil || inserted2 || rec2.OutboxID != "ob-1" {
		t.Fatalf("duplicate outbox should return ob-1, got %+v inserted=%v err=%v", rec2, inserted2, err)
	}

	// Audit entry automatically redacts credentials.
	if err := st.AppendAudit(ctx, AuditRecord{
		AuditID: "aud-1",
		Actor:   "local:shiva",
		Action:  "solve",
		Target:  "t1",
		Result:  "ok",
		Message: "token ghp_1234567890abcdef1234567890abcdef1234 must never persist",
	}); err != nil {
		t.Fatalf("AppendAudit: %v", err)
	}
	audits, err := st.ListAudit(ctx, "t1", 10)
	if err != nil || len(audits) != 1 {
		t.Fatalf("ListAudit: %+v err=%v", audits, err)
	}
	if strings.Contains(audits[0].Message, "ghp_") || !strings.Contains(audits[0].Message, "[REDACTED]") {
		t.Fatalf("expected secret redacted in audit log, got %q", audits[0].Message)
	}

	// Artifact store saves content with sha256 and rejects traversal.
	art, err := st.Artifacts().PutBytes(ctx, "t1", "patch", "patch.diff", []byte("--- a/x\n+++ b/x\n"))
	if err != nil || art.SHA256 == "" {
		t.Fatalf("Artifacts.PutBytes: %+v err=%v", art, err)
	}
	if _, err := st.Artifacts().PutBytes(ctx, "t1", "patch", "../escape.diff", []byte("bad")); err == nil {
		t.Fatal("expected artifact path traversal rejection")
	}
}

func TestV2PathLocksEventsIdempotencyAndBackupRestore(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	clk := &fixedClock{t: time.Date(2026, 12, 27, 13, 0, 0, 0, time.UTC)}

	st, err := OpenStore(ctx, filepath.Join(tmp, "state.db"), filepath.Join(tmp, "artifacts"), clk)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer st.Close()

	ver, err := st.SchemaVersion(ctx)
	if err != nil || ver < 2 {
		t.Fatalf("expected schema version >= 2, got %d (err=%v)", ver, err)
	}

	_ = st.UpsertRepository(ctx, RepositoryRecord{RepoID: "repo-1", RootPath: "/tmp/r", PolicyDigest: "d1"})
	grant := GrantRecord{
		GrantID: "g1", RepoID: "repo-1", CanonicalKey: "gh:1", Actor: "gh:shiva",
		SourceKind: "github", IssueSnapshot: "bug", AllowedPaths: []string{"src/orders"},
		Permissions: []string{"implement"}, MaxSeconds: 100, MaxAttempts: 2, MaxRevisions: 2,
		ExpiresAt: clk.Now().Add(time.Hour), Validity: core.GrantActive, PolicyRev: "1",
	}
	t1 := TaskRecord{
		TaskID: "t1", CanonicalKey: "gh:1", RepoID: "repo-1", AgentName: "a1",
		SourceKind: "github", ObjectiveSnapshot: "fix1", State: core.TaskAuthorized,
		GrantID: "g1", BaseRev: strings.Repeat("a", 40), Version: 1,
	}
	_, _, err = st.CreateOrGetTaskWithGrant(ctx, t1, grant)
	if err != nil {
		t.Fatalf("CreateOrGetTaskWithGrant t1: %v", err)
	}

	// Path prefix locking: overlapping prefixes block second task until released.
	if err := st.AcquirePathLocks(ctx, "repo-1", "t1", "r1", 1, []string{"src/orders"}, 30*time.Second); err != nil {
		t.Fatalf("AcquirePathLocks t1: %v", err)
	}
	if err := st.AcquirePathLocks(ctx, "repo-1", "t2", "r2", 1, []string{"src"}, 30*time.Second); err == nil {
		t.Fatal("expected overlapping prefix 'src' to block against 'src/orders'")
	}
	if err := st.AcquirePathLocks(ctx, "repo-1", "t2", "r2", 1, []string{"docs"}, 30*time.Second); err != nil {
		t.Fatalf("non-overlapping path 'docs' should succeed: %v", err)
	}
	if err := st.ReleasePathLocks(ctx, "t1"); err != nil {
		t.Fatalf("ReleasePathLocks t1: %v", err)
	}
	if err := st.AcquirePathLocks(ctx, "repo-1", "t2", "r2", 1, []string{"src"}, 30*time.Second); err != nil {
		t.Fatalf("expected 'src' lock to succeed after release: %v", err)
	}

	// Grant revocation works immediately.
	if err := st.UpdateGrantValidity(ctx, "g1", core.GrantRevoked); err != nil {
		t.Fatalf("UpdateGrantValidity: %v", err)
	}
	gotGrant, err := st.GetGrant(ctx, "g1")
	if err != nil || gotGrant.Validity != core.GrantRevoked {
		t.Fatalf("expected GrantRevoked, got %+v err=%v", gotGrant, err)
	}

	// Task events append & paginate with redaction.
	if _, err := st.AppendTaskEvent(ctx, "t1", "repo-1", "r1", "evidence.graded", `{"msg":"token ghp_1234567890abcdef1234567890abcdef1234"}`); err != nil {
		t.Fatalf("AppendTaskEvent: %v", err)
	}
	evs, nextCur, err := st.ListTaskEvents(ctx, "repo-1", 0, 10)
	if err != nil || len(evs) != 1 || nextCur != evs[0].Seq {
		t.Fatalf("ListTaskEvents: evs=%+v cur=%d err=%v", evs, nextCur, err)
	}
	if strings.Contains(evs[0].PayloadJSON, "ghp_") {
		t.Fatalf("expected secret redacted in task event: %s", evs[0].PayloadJSON)
	}

	// Idempotency keys replay identical payload and conflict on differing payload.
	if err := st.SaveIdempotency(ctx, IdempotencyRecord{
		KeyID: "k1", Actor: "local:shiva", Route: "POST /v1/tasks",
		PayloadDigest: "sha256:aaa", StatusCode: 202, ResponseJSON: `{"taskId":"t1"}`,
	}); err != nil {
		t.Fatalf("SaveIdempotency: %v", err)
	}
	rec, found, err := st.CheckIdempotency(ctx, "k1", "local:shiva", "POST /v1/tasks", "sha256:aaa")
	if err != nil || !found || rec.StatusCode != 202 {
		t.Fatalf("CheckIdempotency match: found=%v rec=%+v err=%v", found, rec, err)
	}
	if _, _, err := st.CheckIdempotency(ctx, "k1", "local:shiva", "POST /v1/tasks", "sha256:bbb"); core.ExitCodeOf(err) != core.ExitBlocked {
		t.Fatalf("expected conflict error on mismatched payload digest, got %d (%v)", core.ExitCodeOf(err), err)
	}

	// Consistent backup & paused restore (T23).
	if _, err := st.Artifacts().PutBytes(ctx, "t1", "patch", "p.diff", []byte("diff content")); err != nil {
		t.Fatalf("PutBytes: %v", err)
	}
	backupDir := filepath.Join(tmp, "backup")
	if err := st.Backup(ctx, backupDir); err != nil {
		t.Fatalf("Backup: %v", err)
	}

	restoredHome := filepath.Join(tmp, "restored-home")
	stRestored, err := RestoreBackup(ctx, backupDir, filepath.Join(restoredHome, "state.db"), filepath.Join(restoredHome, "artifacts"), clk)
	if err != nil {
		t.Fatalf("RestoreBackup: %v", err)
	}
	defer stRestored.Close()

	ds, err := stRestored.GetDaemonState(ctx)
	if err != nil || !ds.PausedAll {
		t.Fatalf("expected restored instance to start pausedAll=true, got %+v err=%v", ds, err)
	}
	reloadedTask, err := stRestored.GetTask(ctx, "t1")
	if err != nil || reloadedTask.TaskID != "t1" {
		t.Fatalf("expected restored task t1, got %+v err=%v", reloadedTask, err)
	}

	// Verify direct v1+v2 helpers: SetDaemonRuntime, cursors, schedules, memories, skills, ledger, evidence invalidation.
	if err := st.SetDaemonRuntime(ctx, 12345, filepath.Join(tmp, "m.sock")); err != nil {
		t.Fatalf("SetDaemonRuntime: %v", err)
	}
	if _, err := st.GetRepository(ctx, "repo-1"); err != nil {
		t.Fatalf("GetRepository: %v", err)
	}
	if err := st.SetCursor(ctx, "gh_etag", `"v1"`); err != nil {
		t.Fatalf("SetCursor: %v", err)
	}
	if cur, err := st.GetCursor(ctx, "gh_etag"); err != nil || cur != `"v1"` {
		t.Fatalf("GetCursor: %q err=%v", cur, err)
	}
	if isNew, err := st.RecordEventIfNew(ctx, EventRecord{EventID: "e1", SourceID: "gh:r", LogicalKey: "lk1", Status: "ok"}); err != nil || !isNew {
		t.Fatalf("RecordEventIfNew 1: %v err=%v", isNew, err)
	}
	if isNew2, _ := st.RecordEventIfNew(ctx, EventRecord{EventID: "e2", SourceID: "gh:r", LogicalKey: "lk1", Status: "ok"}); isNew2 {
		t.Fatal("expected duplicate event rejected")
	}
	if err := st.UpsertSchedule(ctx, ScheduleRecord{ScheduleKey: "s1", RepoID: "repo-1", AgentName: "a1", CronExpr: "*/15 * * * *"}); err != nil {
		t.Fatalf("UpsertSchedule: %v", err)
	}
	if scheds, err := st.ListSchedules(ctx, "repo-1"); err != nil || len(scheds) != 1 {
		t.Fatalf("ListSchedules: %+v err=%v", scheds, err)
	}
	if _, err := st.AcquireLease(ctx, "t1", "r1", "verify", "executable", "", time.Minute); err != nil {
		t.Fatalf("AcquireLease r1: %v", err)
	}
	if err := st.SaveEvidence(ctx, EvidenceRecord{EvidenceID: "ev1", TaskID: "t1", RunID: "r1", BaseRev: t1.BaseRev, CandidateTree: strings.Repeat("b", 40), Grade: core.GradeV3, Disposition: core.DispositionReady, Valid: true, EvidenceJSON: "{}"}); err != nil {
		t.Fatalf("SaveEvidence: %v", err)
	}
	if latest, err := st.LatestEvidence(ctx, "t1"); err != nil || latest.EvidenceID != "ev1" {
		t.Fatalf("LatestEvidence: %+v err=%v", latest, err)
	}
	if n, err := st.InvalidateEvidenceForRepo(ctx, "repo-1", strings.Repeat("c", 40), "moved"); err != nil || n != 1 {
		t.Fatalf("InvalidateEvidenceForRepo: n=%d err=%v", n, err)
	}
	if err := st.UpdateTaskRemoteMarker(ctx, "t1", "pr#99"); err != nil {
		t.Fatalf("UpdateTaskRemoteMarker: %v", err)
	}
	cost0 := int64(50)
	if err := st.RecordLedger(ctx, LedgerRecord{LedgerID: "l1", TaskID: "t1", RunID: "r1", Kind: "adapter", ReservedSeconds: 10, UsedSeconds: 5, CostMicrosUSD: &cost0, Settled: true}); err != nil {
		t.Fatalf("RecordLedger: %v", err)
	}
	if err := st.ReserveBudget(ctx, "res1", "t1", "r2", 30, 100, 0); err != nil {
		t.Fatalf("ReserveBudget: %v", err)
	}
	if err := st.ReleaseReservation(ctx, "t1", "r2"); err != nil {
		t.Fatalf("ReleaseReservation: %v", err)
	}
	cost := int64(250)
	if err := st.ReserveBudget(ctx, "res2", "t1", "r3", 20, 100, 500); err != nil {
		t.Fatalf("ReserveBudget costed: %v", err)
	}
	if err := st.SettleReservation(ctx, "t1", "r3", 10, 100, 40, &cost); err != nil {
		t.Fatalf("SettleReservation costed: %v", err)
	}
	if err := st.SettleReservation(ctx, "t1", "r4", 5, 50, 20, nil); err != nil {
		t.Fatalf("SettleReservation unknown cost: %v", err)
	}
	if err := st.ReserveBudget(ctx, "res3", "t1", "r5", 10, 100, 500); core.ExitCodeOf(err) != core.ExitResourceLimit {
		t.Fatalf("expected ExitResourceLimit on unknown cost under ceiling, got %d (%v)", core.ExitCodeOf(err), err)
	}
	if _, _, err := st.CreateOrGetOutbox(ctx, OutboxRecord{OutboxID: "ob_s", SideEffectKey: "sk_s", TaskID: "t1", Operation: "publish-pr", Status: "uncertain", ResultJSON: "{}"}); err != nil {
		t.Fatalf("CreateOrGetOutbox: %v", err)
	}
	if obs, err := st.ListOutboxByStatus(ctx, "uncertain"); err != nil || len(obs) != 1 {
		t.Fatalf("ListOutboxByStatus: %+v err=%v", obs, err)
	}
	_ = st.MarkOutboxComplete(ctx, "ob_s", "completed", "{}")
	if cnt, err := st.ActiveLeaseCount(ctx); err != nil || cnt < 0 {
		t.Fatalf("ActiveLeaseCount: %d err=%v", cnt, err)
	}
	_ = st.InsertMemory(ctx, MemoryRecord{MemoryID: "m1", RepoID: "repo-1", Component: "c", Principal: "p", DataClass: "internal", ModelDest: "local-only", Kind: "observation", Title: "t", Body: "b"})
	if mems, err := st.QueryMemories(ctx, "repo-1", "c", "p", "internal", "local-only", 10); err != nil || len(mems) != 1 {
		t.Fatalf("QueryMemories: %+v err=%v", mems, err)
	}
	_ = st.UpsertSkillGrant(ctx, SkillGrantRecord{SkillID: "sk1", RepoID: "repo-1", Name: "smoke", Version: "1.0.0", ContentDigest: "sha256:abc", Status: "approved"})
	if sk, err := st.GetSkillGrant(ctx, "repo-1", "smoke"); err != nil || sk.Status != "approved" {
		t.Fatalf("GetSkillGrant: %+v err=%v", sk, err)
	}
	_ = st.MarkSkillGrantStale(ctx, "repo-1", "smoke")
}
