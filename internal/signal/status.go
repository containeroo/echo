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

// HealthObservation describes persisted and deadline-derived facts at a single observation time.
type HealthObservation struct {
	// Now is the reference instant used to evaluate the schedule.
	Now time.Time
	// Expected is the next scheduled check-in, if monitoring has been armed.
	Expected *time.Time
	// Alerting indicates that a missing transition has already been persisted.
	Alerting bool
	// RuntimeOverdue reports an unfinished execution beyond its runtime deadline.
	RuntimeOverdue bool
	// RuntimeReason identifies the expired execution deadline.
	RuntimeReason string
}

// ApplyHealth derives visible health from persisted facts without changing the monitoring lifecycle.
func (m *Record) ApplyHealth(o HealthObservation) {
	m.ObservedAt = o.Now
	m.NextExpected = o.Expected
	m.Late = false

	if m.PauseMode != "" {
		m.Status = Paused
		m.NextExpected = nil
		m.FailureReason = ""
		return
	}
	if o.Alerting {
		// A persisted explicit failure remains missing even before the next scheduled deadline.
		m.Status = Missing
		return
	}
	if o.RuntimeOverdue {
		m.Status = Missing
		m.FailureReason = o.RuntimeReason
		if m.FailureReason == "" {
			m.FailureReason = "Runtime exceeded"
		}
		return
	}

	m.Status = m.StatusDue(o.Expected, o.Now)
	m.FailureReason = ""
	if m.Status == Missing {
		m.FailureReason = "Ping deadline exceeded"
		return
	}
	m.Late = m.Status == Active && o.Expected != nil && !o.Now.Before(*o.Expected)
}
