package runtime

import (
	"context"
	"fmt"
	"time"

	"github.com/RavaniRoshan/maintai/internal/policy"
	"github.com/RavaniRoshan/maintai/internal/state"
	"github.com/google/uuid"
)

// RunScheduleTick evaluates active UTC cron schedules and triggers at most ONE bounded
// catch-up assessment per routine when one or more scheduled ticks were missed (R08, T08).
func (s *Service) RunScheduleTick(ctx context.Context, now time.Time) (int, error) {
	if ds, err := s.store.GetDaemonState(ctx); err == nil && ds.PausedAll {
		return 0, nil
	}
	schedules, err := s.store.ListSchedules(ctx, "")
	if err != nil {
		return 0, err
	}

	nowUTC := now.UTC()
	triggered := 0
	for _, sched := range schedules {
		if sched.Paused {
			continue
		}
		var lastRun time.Time
		if sched.LastRunAt != "" {
			lastRun, _ = time.Parse(time.RFC3339Nano, sched.LastRunAt)
		}
		due, nextRun, missed, err := policy.EvaluateCronCatchUp(sched.CronExpr, lastRun, nowUTC)
		if err != nil {
			continue
		}
		if !due {
			continue
		}

		// Persist updated LastRunAt and NextRunAt so missed occurrences trigger at most one catch-up.
		sched.LastRunAt = nowUTC.Format(time.RFC3339Nano)
		sched.NextRunAt = nextRun.Format(time.RFC3339Nano)
		if err := s.store.UpsertSchedule(ctx, sched); err != nil {
			return triggered, err
		}
		_ = s.store.AppendAudit(ctx, state.AuditRecord{
			AuditID: "aud_" + uuid.NewString()[:10],
			Actor:   "scheduler:cron",
			Action:  "schedule-tick",
			Target:  sched.ScheduleKey,
			Result:  "ok",
			Message: fmt.Sprintf("triggered single bounded run (missed=%d next=%s)", missed, sched.NextRunAt),
		})
		triggered++
	}
	return triggered, nil
}
