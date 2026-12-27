package policy

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
)

const DefaultMinCronIntervalMinutes = 5

// ValidateCronUTC checks 5-field UTC cron expressions and enforces minimum cadence.
func ValidateCronUTC(expr string, minIntervalMinutes int) error {
	fields := strings.Fields(expr)
	if len(fields) != 5 || expr != strings.Join(fields, " ") {
		return core.InvalidInput("invalid_cron", fmt.Sprintf("scheduleUTC %q must have 5 single-space separated fields", expr))
	}
	bounds := []struct {
		name string
		min  int
		max  int
	}{
		{"minute", 0, 59},
		{"hour", 0, 23},
		{"day-of-month", 1, 31},
		{"month", 1, 12},
		{"day-of-week", 0, 7},
	}

	minSet := make([]bool, 60)
	for i, field := range fields {
		vals, err := parseCronField(field, bounds[i].min, bounds[i].max)
		if err != nil {
			return core.InvalidInput("invalid_cron", fmt.Sprintf("invalid %s field %q in %q: %v", bounds[i].name, field, expr, err))
		}
		if i == 0 {
			for _, v := range vals {
				minSet[v] = true
			}
		}
	}

	if minIntervalMinutes > 1 && fields[1] == "*" && fields[2] == "*" && fields[3] == "*" && fields[4] == "*" {
		var mins []int
		for m, ok := range minSet {
			if ok {
				mins = append(mins, m)
			}
		}
		if len(mins) > 1 {
			minGap := 60
			for i := 1; i < len(mins); i++ {
				if gap := mins[i] - mins[i-1]; gap < minGap {
					minGap = gap
				}
			}
			if wrapGap := 60 - mins[len(mins)-1] + mins[0]; wrapGap < minGap {
				minGap = wrapGap
			}
			if minGap < minIntervalMinutes {
				return core.InvalidInput("cron_interval_too_frequent", fmt.Sprintf("scheduleUTC %q fires every %d minutes, below minimum %d minutes", expr, minGap, minIntervalMinutes))
			}
		}
	}
	return nil
}

func parseCronField(field string, minVal, maxVal int) ([]int, error) {
	if field == "" {
		return nil, fmt.Errorf("empty field")
	}
	var out []int
	parts := strings.Split(field, ",")
	for _, part := range parts {
		if part == "" {
			return nil, fmt.Errorf("empty list element")
		}
		step := 1
		rangePart := part
		if strings.Contains(part, "/") {
			halves := strings.Split(part, "/")
			if len(halves) != 2 {
				return nil, fmt.Errorf("multiple slashes in %q", part)
			}
			rangePart = halves[0]
			s, err := strconv.Atoi(halves[1])
			if err != nil || s <= 0 {
				return nil, fmt.Errorf("step must be positive integer in %q", part)
			}
			step = s
		}

		start, end := minVal, maxVal
		if rangePart != "*" {
			if strings.Contains(rangePart, "-") {
				bounds := strings.Split(rangePart, "-")
				if len(bounds) != 2 {
					return nil, fmt.Errorf("invalid range %q", rangePart)
				}
				var err error
				start, err = strconv.Atoi(bounds[0])
				if err != nil {
					return nil, fmt.Errorf("invalid range start %q", bounds[0])
				}
				end, err = strconv.Atoi(bounds[1])
				if err != nil {
					return nil, fmt.Errorf("invalid range end %q", bounds[1])
				}
				if start > end {
					return nil, fmt.Errorf("range start %d > end %d", start, end)
				}
			} else {
				val, err := strconv.Atoi(rangePart)
				if err != nil {
					return nil, fmt.Errorf("invalid number %q", rangePart)
				}
				start = val
				if strings.Contains(part, "/") {
					end = maxVal
				} else {
					end = val
				}
			}
		}

		if start < minVal || end > maxVal {
			return nil, fmt.Errorf("value out of range [%d,%d]", minVal, maxVal)
		}
		for v := start; v <= end; v += step {
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no matching values")
	}
	return out, nil
}

type parsedCron struct {
	mins   map[int]bool
	hours  map[int]bool
	doms   map[int]bool
	months map[int]bool
	dows   map[int]bool
}

func parseCronSchedule(expr string) (parsedCron, error) {
	if err := ValidateCronUTC(expr, 1); err != nil {
		return parsedCron{}, err
	}
	fields := strings.Fields(expr)
	toMap := func(vals []int, wrap7 bool) map[int]bool {
		m := make(map[int]bool, len(vals))
		for _, v := range vals {
			if wrap7 && v == 7 {
				v = 0
			}
			m[v] = true
		}
		return m
	}
	mins, _ := parseCronField(fields[0], 0, 59)
	hours, _ := parseCronField(fields[1], 0, 23)
	doms, _ := parseCronField(fields[2], 1, 31)
	months, _ := parseCronField(fields[3], 1, 12)
	dows, _ := parseCronField(fields[4], 0, 7)
	return parsedCron{
		mins:   toMap(mins, false),
		hours:  toMap(hours, false),
		doms:   toMap(doms, false),
		months: toMap(months, false),
		dows:   toMap(dows, true),
	}, nil
}

func (c parsedCron) matches(t time.Time) bool {
	u := t.UTC()
	return c.mins[u.Minute()] &&
		c.hours[u.Hour()] &&
		c.doms[u.Day()] &&
		c.months[int(u.Month())] &&
		c.dows[int(u.Weekday())]
}

// NextCronRun computes the earliest UTC timestamp strictly after `after` matching expr.
func NextCronRun(expr string, after time.Time) (time.Time, error) {
	sched, err := parseCronSchedule(expr)
	if err != nil {
		return time.Time{}, err
	}
	cur := after.UTC().Truncate(time.Minute).Add(time.Minute)
	limit := cur.Add(366 * 24 * time.Hour)
	for !cur.After(limit) {
		if sched.matches(cur) {
			return cur, nil
		}
		cur = cur.Add(time.Minute)
	}
	return time.Time{}, core.InvalidInput("cron_unreachable", fmt.Sprintf("cron %q did not match within 366 days", expr))
}

// EvaluateCronCatchUp counts missed ticks between lastRun and now while returning at most one bounded catch-up due flag (R08, T08).
func EvaluateCronCatchUp(expr string, lastRun, now time.Time) (due bool, nextRun time.Time, missedCount int, err error) {
	nowUTC := now.UTC()
	nextRun, err = NextCronRun(expr, nowUTC)
	if err != nil {
		return false, time.Time{}, 0, err
	}
	if lastRun.IsZero() {
		return true, nextRun, 1, nil
	}
	cur := lastRun.UTC()
	// Bound catch-up scanning window to 30 days to guarantee finite O(1)-bounded work.
	if nowUTC.Sub(cur) > 30*24*time.Hour {
		cur = nowUTC.Add(-30 * 24 * time.Hour)
	}
	for {
		tick, err := NextCronRun(expr, cur)
		if err != nil {
			return false, time.Time{}, 0, err
		}
		if tick.After(nowUTC) {
			break
		}
		missedCount++
		cur = tick
		if missedCount >= 1000 {
			break
		}
	}
	return missedCount > 0, nextRun, missedCount, nil
}
