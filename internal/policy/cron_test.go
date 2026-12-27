package policy

import (
	"testing"
	"time"
)

func TestCronNextRunAndBoundedCatchUpT08(t *testing.T) {
	base := time.Date(2026, 12, 27, 1, 50, 0, 0, time.UTC)
	next, err := NextCronRun("0 2 * * *", base)
	if err != nil {
		t.Fatalf("NextCronRun: %v", err)
	}
	want := time.Date(2026, 12, 27, 2, 0, 0, 0, time.UTC)
	if !next.Equal(want) {
		t.Fatalf("NextCronRun = %s, want %s", next, want)
	}

	// Simulate 3 missed 15-minute runs: lastRun at 12:00, now at 12:50 -> missedCount=3, due=true (caller triggers at most 1 catch-up).
	last := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	now := time.Date(2026, 12, 27, 12, 50, 0, 0, time.UTC)
	due, nextAfter, missed, err := EvaluateCronCatchUp("*/15 * * * *", last, now)
	if err != nil {
		t.Fatalf("EvaluateCronCatchUp: %v", err)
	}
	if !due || missed != 3 {
		t.Fatalf("expected due=true missed=3, got due=%v missed=%d", due, missed)
	}
	wantNext := time.Date(2026, 12, 27, 13, 0, 0, 0, time.UTC)
	if !nextAfter.Equal(wantNext) {
		t.Fatalf("nextAfter = %s, want %s", nextAfter, wantNext)
	}
}
