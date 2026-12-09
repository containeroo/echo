// Package signal defines the lifecycle of expected pings.
package signal

import "time"

// Status describes the current state of a signal.
type Status string

const (
	// Waiting indicates that a signal has no active deadline yet.
	Waiting Status = "waiting"
	// Active indicates that a signal has not exceeded its deadline and grace period.
	Active Status = "active"
	// Missing indicates an explicit failure or an absent ping beyond its grace period.
	Missing Status = "missing"
	// Paused indicates that schedule and runtime monitoring are suspended.
	Paused Status = "paused"
)

// Label returns the human-readable signal status.
func (s Status) Label() string {
	switch s {
	case Waiting:
		return "Waiting"
	case Active:
		return "Active"
	case Missing:
		return "Missing"
	case Paused:
		return "Paused"
	default:
		return string(s)
	}
}

// Schedule starts at the first ping or when armed and advances with subsequent pings.
type Schedule struct {
	// Cron contains an optional five-field cron expression.
	Cron string
	// Timezone names the IANA timezone used by a cron schedule.
	Timezone string
	// ExpectedEvery is the allowed interval between pings when cron is unused.
	ExpectedEvery time.Duration
	// GracePeriod extends the scheduled deadline before the signal becomes missing.
	GracePeriod time.Duration
}

// StatusDue classifies the expected ping deadline including its grace period.
func (s Schedule) StatusDue(expected *time.Time, now time.Time) Status {
	if expected == nil {
		return Waiting
	}

	if now.Before(expected.Add(s.GracePeriod)) {
		return Active
	}

	return Missing
}
