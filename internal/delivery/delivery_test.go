package delivery

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/state"
)

type fixedClock struct{ t time.Time }

func (f fixedClock) Now() time.Time { return f.t }

func TestExportLocalBundleIdempotentAndRedacted(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	clk := fixedClock{t: time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)}
	st, err := state.OpenStore(ctx, filepath.Join(tmp, "state.db"), filepath.Join(tmp, "artifacts"), clk)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer st.Close()

	_ = st.UpsertRepository(ctx, state.RepositoryRecord{RepoID: "repo-1", RootPath: "/tmp/r"})
	grant := state.GrantRecord{
		GrantID: "g1", RepoID: "repo-1", CanonicalKey: "local:142", Actor: "local:shiva",
		SourceKind: "file", IssueSnapshot: "Fix orders", AllowedPaths: []string{"src/orders"},
		Permissions: []string{"implement", "verify", "export"}, MaxSeconds: 60, MaxAttempts: 2, MaxRevisions: 1,
		ExpiresAt: clk.Now().Add(time.Hour), Validity: core.GrantActive, PolicyRev: "1",
	}
	task := state.TaskRecord{
		TaskID: "t_142", CanonicalKey: "local:142", RepoID: "repo-1", AgentName: "orders",
		SourceKind: "file", ObjectiveSnapshot: "Fix pagination", State: core.TaskPublishing,
		GrantID: "g1", BaseRev: strings.Repeat("1", 40), Version: 1,
	}
	_, _, _ = st.CreateOrGetTaskWithGrant(ctx, task, grant)

	ev := core.VerificationEvidence{
		Version:              1,
		TaskID:               "t_142",
		RunID:                "r_01",
		Base:                 strings.Repeat("1", 40),
		CandidateTree:        strings.Repeat("2", 40),
		EnvironmentRef:       "bwrap-local",
		WitnessRef:           "pytest-witness",
		BaseWitness:          core.BaseExpectedFailure,
		CandidateWitness:     core.CandidatePass,
		ExistingFailures:     []string{},
		NewFailures:          []string{},
		SuiteIntact:          true,
		RequiredChecksPassed: true,
		IntegrationPassed:    false,
		Grade:                core.GradeV3,
		Disposition:          core.DispositionReady,
		Gaps:                 []string{},
	}

	outDir := filepath.Join(tmp, "bundles", "t_142")
	bundle1, err := ExportLocalBundle(ctx, st, LocalExportInput{
		OutputDir:    outDir,
		Task:         task,
		Evidence:     ev,
		Patch:        "--- a/src/orders/pagination.py\n+++ b/src/orders/pagination.py\n",
		ChangedFiles: []string{"src/orders/pagination.py"},
		Summary:      "Fixed pagination; note ghp_1234567890abcdef1234567890abcdef1234 never leaks",
		CheckCommand: "pytest -q",
	})
	if err != nil {
		t.Fatalf("ExportLocalBundle: %v", err)
	}

	reportBytes, err := os.ReadFile(bundle1.ReportPath)
	if err != nil {
		t.Fatalf("read report.md: %v", err)
	}
	if strings.Contains(string(reportBytes), "ghp_") || !strings.Contains(string(reportBytes), "V3") {
		t.Fatalf("report.md missing V3 or leaked secret: %s", string(reportBytes))
	}

	var decodedEv core.VerificationEvidence
	evBytes, _ := os.ReadFile(bundle1.EvidencePath)
	if err := json.Unmarshal(evBytes, &decodedEv); err != nil || decodedEv.Grade != core.GradeV3 {
		t.Fatalf("invalid exported evidence.json: %v", err)
	}

	// Idempotent second call for same task & candidateTree reuses outbox without duplicate error.
	bundle2, err := ExportLocalBundle(ctx, st, LocalExportInput{
		OutputDir:    outDir,
		Task:         task,
		Evidence:     ev,
		Patch:        "--- a/src/orders/pagination.py\n+++ b/src/orders/pagination.py\n",
		ChangedFiles: []string{"src/orders/pagination.py"},
		Summary:      "Fixed pagination",
		CheckCommand: "pytest -q",
	})
	if err != nil || bundle2.OutboxID != bundle1.OutboxID {
		t.Fatalf("expected idempotent outbox ID %s, got %+v err=%v", bundle1.OutboxID, bundle2, err)
	}

	// Blocked evidence cannot be exported as a ready bundle.
	blockedEv := ev
	blockedEv.Disposition = core.DispositionBlocked
	if _, err := ExportLocalBundle(ctx, st, LocalExportInput{
		OutputDir: outDir,
		Task:      task,
		Evidence:  blockedEv,
		Patch:     "...",
	}); core.ExitCodeOf(err) != core.ExitBlocked {
		t.Fatalf("expected ExitBlocked when exporting blocked evidence, got %d (%v)", core.ExitCodeOf(err), err)
	}
}

type timeoutThenFoundPRClient struct {
	createCalls int
	createdPR   int
}

func (c *timeoutThenFoundPRClient) FindPRByMarker(_ context.Context, _, _, _ string) (int, bool, error) {
	if c.createdPR > 0 {
		return c.createdPR, true, nil
	}
	return 0, false, nil
}

func (c *timeoutThenFoundPRClient) CreatePR(_ context.Context, _, _, _, _, _ string, _ bool) (int, error) {
	c.createCalls++
	c.createdPR = 421
	return 0, ErrRemoteTimeout
}

func TestPublishGuardedPRReconcilesAfterTimeoutWithoutDuplicate(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	clk := fixedClock{t: time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)}
	st, err := state.OpenStore(ctx, filepath.Join(tmp, "state.db"), filepath.Join(tmp, "artifacts"), clk)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer st.Close()

	_ = st.UpsertRepository(ctx, state.RepositoryRecord{RepoID: "repo-1", RootPath: "/tmp/r"})
	grant := state.GrantRecord{
		GrantID: "g1", RepoID: "repo-1", CanonicalKey: "gh:142", Actor: "gh:shiva",
		SourceKind: "github", IssueSnapshot: "Fix orders", AllowedPaths: []string{"src/orders"},
		Permissions: []string{"implement", "verify", "publish"}, MaxSeconds: 60, MaxAttempts: 2, MaxRevisions: 1,
		ExpiresAt: clk.Now().Add(time.Hour), Validity: core.GrantActive, PolicyRev: "1",
	}
	task := state.TaskRecord{
		TaskID: "t_142", CanonicalKey: "gh:142", RepoID: "repo-1", AgentName: "orders",
		SourceKind: "github", ObjectiveSnapshot: "Fix pagination", State: core.TaskPublishing,
		GrantID: "g1", BaseRev: strings.Repeat("1", 40), Version: 1,
	}
	_, _, _ = st.CreateOrGetTaskWithGrant(ctx, task, grant)

	ev := core.VerificationEvidence{
		Version: 1, TaskID: "t_142", RunID: "r_01", Base: strings.Repeat("1", 40), CandidateTree: strings.Repeat("2", 40),
		EnvironmentRef: "bwrap", WitnessRef: "w1", BaseWitness: core.BaseExpectedFailure, CandidateWitness: core.CandidatePass,
		ExistingFailures: []string{}, NewFailures: []string{}, SuiteIntact: true, RequiredChecksPassed: true,
		Grade: core.GradeV3, Disposition: core.DispositionReady, Gaps: []string{},
	}

	client := &timeoutThenFoundPRClient{}
	in := PublishPRInput{
		Repo: "org/orders", HeadBranch: "maintainer/orders/t_142", BaseBranch: "main",
		Task: task, Evidence: ev, Title: "Fix pagination", Body: "Evidence",
	}

	// First attempt creates PR remotely then times out -> returns ExitUncertain.
	if _, err := PublishGuardedPR(ctx, st, client, in); core.ExitCodeOf(err) != core.ExitUncertain {
		t.Fatalf("expected ExitUncertain after timeout, got %d (%v)", core.ExitCodeOf(err), err)
	}

	// Retry reconciles by marker and reuses PR 421 without calling CreatePR a second time.
	res, err := PublishGuardedPR(ctx, st, client, in)
	if err != nil {
		t.Fatalf("reconciled PublishGuardedPR failed: %v", err)
	}
	if res.PRNumber != 421 || !res.Reused || client.createCalls != 1 {
		t.Fatalf("expected reconciled PR 421 with 1 create call, got %+v createCalls=%d", res, client.createCalls)
	}
}
