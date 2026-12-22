package maintenance

import "time"

// Category identifies a bounded housekeeping work category.
type Category string

const (
	// Deliveries identifies terminal notification records.
	Deliveries Category = "deliveries"
	// Events identifies age-based and non-ping count pruning.
	Events Category = "events"
	// Runs identifies completed execution pruning.
	Runs Category = "runs"
	// Pauses identifies closed pause pruning.
	Pauses Category = "pauses"
	// Sessions identifies expired browser session pruning.
	Sessions Category = "sessions"
	// Pings identifies count-based ping history pruning.
	Pings Category = "pings"
)

// Categories returns the fixed maintenance metric categories.
func Categories() []Category {
	return []Category{Deliveries, Events, Runs, Pauses, Sessions, Pings}
}

// Outcome classifies a completed maintenance operation.
type Outcome string

const (
	// Success identifies a completed operation.
	Success Outcome = "success"
	// Deferred identifies contention or remaining work after a pass.
	Deferred Outcome = "deferred"
	// Error identifies an unsuccessful operation.
	Error Outcome = "error"
)

// Outcomes returns the fixed maintenance metric outcomes.
func Outcomes() []Outcome {
	return []Outcome{Success, Deferred, Error}
}

// Observer receives committed cleanup counts and timings without coupling persistence to Prometheus.
type Observer interface {
	// ObserveBatch records one attempted retention batch and its committed primary rows.
	ObserveBatch(Category, Outcome, int64, time.Duration)
	// ObserveBacklog reports unfinished sweeps from the latest persisted pass.
	ObserveBacklog(general int, pings bool)
	// ObserveCycle records a due maintenance pass, including yields and final status persistence.
	ObserveCycle(Outcome, time.Duration)
}
