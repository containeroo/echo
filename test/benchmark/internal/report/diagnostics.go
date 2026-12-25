package report

import (
	"time"
)

// ExtendedDiagnostics records optional statement, wait-event and integrated CPU measurements.
type ExtendedDiagnostics struct {
	// Interval is the configured spacing between activity observations.
	Interval time.Duration `json:"interval_ns"`
	// ActivitySamples counts completed activity snapshots.
	ActivitySamples int `json:"activity_samples"`
	// Activity contains summed backend observations, not elapsed wait time.
	Activity []BackendActivity `json:"activity"`
	// History contains periodic event storage estimates and durable pruning counts.
	History []HistorySample `json:"history_samples,omitempty"`
	// Statements contains the most expensive statements by cumulative execution time.
	Statements []StatementCost `json:"statements"`
	// StatementWAL ranks WAL producers independently of execution time.
	StatementWAL *StatementWAL `json:"statement_wal,omitempty"`
	// CPU records integrated PostgreSQL container CPU usage across its measurement boundaries.
	CPU CPUUsage `json:"postgres_cpu"`
}

// HistorySample observes retention without counting every event during ingestion.
type HistorySample struct {
	// At is the database statement timestamp.
	At time.Time `json:"at"`
	// EstimatedLiveEvents includes all live event kinds, not just pings.
	EstimatedLiveEvents int64 `json:"estimated_live_events"`
	// EstimatedDeadEvents counts estimated dead event tuples awaiting reclamation.
	EstimatedDeadEvents int64 `json:"estimated_dead_events"`
	// PrunedPings counts committed ping deletions since migration.
	PrunedPings int64 `json:"pruned_pings"`
	// EventRelationBytes is allocated event heap, index and auxiliary storage.
	EventRelationBytes int64 `json:"event_relation_bytes"`
}

// BackendActivity groups observations by backend type, state and wait event.
type BackendActivity struct {
	// BackendType identifies the PostgreSQL backend category.
	BackendType string `json:"backend_type"`
	// State identifies the backend activity state when available.
	State string `json:"state"`
	// WaitType identifies the wait-event category when present.
	WaitType string `json:"wait_type"`
	// WaitEvent identifies the observed wait event when present.
	WaitEvent string `json:"wait_event"`
	// Count is the sum of matching backends across samples.
	Count int64 `json:"count"`
}

// StatementCost records measured deltas for one normalized top-level SQL statement.
type StatementCost struct {
	// QueryID identifies the normalized PostgreSQL statement.
	QueryID string `json:"query_id,omitempty"`
	// Query is the normalized SQL text.
	Query string `json:"query"`
	// Calls counts executions during the observation window.
	Calls int64 `json:"calls"`
	// ExecutionMillis is cumulative execution time, not CPU time.
	ExecutionMillis float64 `json:"execution_ms"`
	// Rows counts rows processed by the statement.
	Rows int64 `json:"rows"`
	// SharedReads counts shared blocks read.
	SharedReads int64 `json:"shared_reads"`
	// SharedHits counts shared buffer hits.
	SharedHits int64 `json:"shared_hits"`
	// WALBytes counts WAL bytes attributed to the statement.
	WALBytes float64 `json:"wal_bytes"`
}

// CPUUsage records cgroup v2 CPU accounting differences and their observation interval.
type CPUUsage struct {
	// ElapsedSeconds spans the two CPU counter reads.
	ElapsedSeconds float64 `json:"elapsed_seconds"`
	// UsageMicros is total user and system CPU time.
	UsageMicros int64 `json:"usage_us"`
	// ThrottledMicros is cumulative throttling time, which can exceed elapsed wall time.
	ThrottledMicros int64 `json:"throttled_us"`
	// ThrottledPeriods counts throttled scheduling periods.
	ThrottledPeriods int64 `json:"throttled_periods"`
}

// MeanPercent returns integrated CPU usage in Docker-style percent of one CPU.
func (c CPUUsage) MeanPercent() float64 {
	return float64(c.UsageMicros) / 1e6 / c.ElapsedSeconds * 100
}

// print reports the most expensive SQL and backend observations for an extended run.
func (d ExtendedDiagnostics) print(output *Writer) {
	output.Printf("\nExtended diagnostics (interval %s, %d activity samples):\n", d.Interval, d.ActivitySamples)

	output.Printf(
		"PostgreSQL integrated CPU: %.1f%% (%.3fs CPU over %.3fs; %d throttled periods, %.3fs throttled)\n",
		d.CPU.MeanPercent(), float64(d.CPU.UsageMicros)/1e6, d.CPU.ElapsedSeconds,
		d.CPU.ThrottledPeriods, float64(d.CPU.ThrottledMicros)/1e6)

	output.Println("Backend observations (not wait durations):")

	for _, activity := range d.Activity {
		output.Printf("  %d %s / %s / %s / %s\n", activity.Count, activity.BackendType, activity.State, activity.WaitType, activity.WaitEvent)
	}

	output.Println("Top SQL statements by cumulative execution time (not CPU):")

	for _, statement := range d.Statements {
		output.Printf(
			"  %.3f ms total, %d calls, %.3f ms/call, %.0f WAL bytes: %q\n",
			statement.ExecutionMillis, statement.Calls, statement.ExecutionMillis/float64(statement.Calls), statement.WALBytes, statement.Query)
	}
}
