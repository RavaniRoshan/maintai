package sources

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/policy"
	"github.com/RavaniRoshan/maintai/internal/state"
)

type fixedClock struct{ t time.Time }

func (f fixedClock) Now() time.Time { return f.t }

func TestIngestLocalTaskCreatesAndDeduplicatesCanonicalTask(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	clk := fixedClock{t: time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)}
	st, err := state.OpenStore(ctx, filepath.Join(tmp, "state.db"), filepath.Join(tmp, "artifacts"), clk)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer st.Close()

	_ = st.UpsertRepository(ctx, state.RepositoryRecord{RepoID: "repo-1", RootPath: "/tmp/repo"})
	issuePath := filepath.Join(tmp, "issue-142.md")
	if err := os.WriteFile(issuePath, []byte("# Issue 142\nDrop last order at 100.\n"), 0o644); err != nil {
		t.Fatalf("write issue: %v", err)
	}

	eff := policy.EffectivePolicy{
		Agent:      core.AgentSpec{Name: "orders", Authorization: "trusted"},
		WritePaths: []string{"src/orders", "tests/orders"},
		Limits:     core.AgentLimits{TaskSeconds: 900, MaxAttempts: 3, MaxRevisions: 5, MaxParallel: 1},
	}

	task1, created1, err := IngestLocalTask(ctx, st, clk, LocalTaskInput{
		RepoID:   "repo-1",
		BaseRev:  strings.Repeat("1", 40),
		Actor:    "local:shiva",
		Policy:   eff,
		FilePath: issuePath,
	})
	if err != nil || !created1 {
		t.Fatalf("first IngestLocalTask: created=%v err=%v", created1, err)
	}
	if task1.State != core.TaskAuthorized {
		t.Fatalf("expected TaskAuthorized, got %s", task1.State)
	}

	// Duplicate intake of identical file reuses canonical nonterminal task.
	task2, created2, err := IngestLocalTask(ctx, st, clk, LocalTaskInput{
		RepoID:   "repo-1",
		BaseRev:  strings.Repeat("1", 40),
		Actor:    "local:shiva",
		Policy:   eff,
		FilePath: issuePath,
	})
	if err != nil || created2 || task2.TaskID != task1.TaskID {
		t.Fatalf("expected dedup to %s, got task=%+v created=%v err=%v", task1.TaskID, task2, created2, err)
	}

	// Inline numeric text with --local works cleanly without hitting GitHub.
	task3, created3, err := IngestLocalTask(ctx, st, clk, LocalTaskInput{
		RepoID:    "repo-1",
		BaseRev:   strings.Repeat("1", 40),
		Actor:     "local:shiva",
		Policy:    eff,
		LocalText: "142",
	})
	if err != nil || !created3 || task3.TaskID == task1.TaskID {
		t.Fatalf("expected separate local text task, got %+v created=%v err=%v", task3, created3, err)
	}

	// Missing input fails with InvalidInput.
	if _, _, err := IngestLocalTask(ctx, st, clk, LocalTaskInput{RepoID: "repo-1", BaseRev: strings.Repeat("1", 40), Actor: "local:shiva", Policy: eff}); core.ExitCodeOf(err) != core.ExitInvalidInput {
		t.Fatalf("expected ExitInvalidInput, got %d (%v)", core.ExitCodeOf(err), err)
	}
}
