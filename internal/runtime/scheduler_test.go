package runtime

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/RavaniRoshan/maintai/internal/state"
)

func TestScheduleCatchUpRunsAtMostOncePerRoutineT08(t *testing.T) {
	ctx := context.Background()
	homeDir := filepath.Join(t.TempDir(), "home")
	svc, err := NewService(ctx, homeDir, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	lastRun := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	if err := svc.store.UpsertSchedule(ctx, state.ScheduleRecord{
		ScheduleKey: "repo1:orders",
		RepoID:      "repo1",
		AgentName:   "orders",
		CronExpr:    "*/15 * * * *",
		LastRunAt:   lastRun.Format(time.RFC3339Nano),
		NextRunAt:   lastRun.Add(15 * time.Minute).Format(time.RFC3339Nano),
	}); err != nil {
		t.Fatalf("UpsertSchedule: %v", err)
	}

	// Simulate 3 missed runs (10:15, 10:30, 10:45) at 10:50 -> triggers at most ONE catch-up run!
	now := time.Date(2026, 12, 27, 10, 50, 0, 0, time.UTC)
	ran, err := svc.RunScheduleTick(ctx, now)
	if err != nil || ran != 1 {
		t.Fatalf("expected exactly 1 bounded catch-up run, got ran=%d err=%v", ran, err)
	}

	// Immediate second tick at 10:51 executes 0 runs (nextRun updated to 11:00).
	ran2, err := svc.RunScheduleTick(ctx, now.Add(time.Minute))
	if err != nil || ran2 != 0 {
		t.Fatalf("expected 0 runs after catch-up settled, got ran=%d err=%v", ran2, err)
	}
}
