package core

import "time"

// Clock provides UTC timestamps so time-dependent checks remain deterministic in tests.
type Clock interface {
	Now() time.Time
}

// RealClock returns the current system time normalized to UTC.
type RealClock struct{}

// Now returns time.Now().UTC().
func (RealClock) Now() time.Time {
	return time.Now().UTC()
}
