package report

import (
	"math"
	"time"

	"github.com/containeroo/echo/test/benchmark/internal/load"
)

// SchemaVersion identifies the supported JSON report schema.
const SchemaVersion = 1

// Workload records load and database environment settings, including the deployment pool budget.
type Workload struct {
	// Burst schedules one ping per signal.
	Burst bool `json:"burst,omitempty"`
	// ClientLocation identifies host or Docker load generation; older reports omit it.
	ClientLocation string `json:"client_location,omitempty"`
	// Signals is the number of seeded signal targets.
	Signals int `json:"signals"`
	// OutageSignals counts additional non-pinging signals made overdue.
	OutageSignals int `json:"outage_signals,omitempty"`
	// Concurrency is the number of closed-loop workers.
	Concurrency int `json:"concurrency"`
	// Duration is the configured admission window.
	Duration time.Duration `json:"duration_ns"`
	// Warmup is the configured warmup window.
	Warmup time.Duration `json:"warmup_ns"`
	// DatabaseConnections is the total configured application pool budget, or zero if unspecified.
	DatabaseConnections int `json:"database_connections"`
	// PingHistoryLimit records the enabled count-based maintenance policy.
	PingHistoryLimit int `json:"ping_history_limit,omitempty"`
	// HistoryModel identifies the history storage model; old reports omit it.
	HistoryModel string `json:"history_model,omitempty"`
	// HistoryPerSignal records the pre-seeded ordinary ping population per signal.
	HistoryPerSignal int `json:"history_per_signal,omitempty"`
	// ScatterHistory interleaves expired and recent events in insertion order.
	ScatterHistory bool `json:"scatter_history,omitempty"`
	// ExpiredHistoryPerSignal records the seeded expired ping population per signal.
	ExpiredHistoryPerSignal int `json:"expired_history_per_signal,omitempty"`
	// EventAgeIndex identifies the fixture's global timestamp index; old reports omit it.
	EventAgeIndex string `json:"event_age_index,omitempty"`
	// AnalyzeAfterWarmup indicates whether fixture statistics were refreshed before measurement.
	AnalyzeAfterWarmup bool `json:"analyze_after_warmup,omitempty"`
	// ExplainSampleRate records the fraction of statements sampled by auto_explain.
	ExplainSampleRate float64 `json:"explain_sample_rate,omitempty"`
	// PostgresImage identifies the PostgreSQL image used by the fixture.
	PostgresImage string `json:"postgres_image"`
	// Platform identifies the load generator OS and architecture.
	Platform string `json:"platform"`
}

// IngestionSettings records the enabled per-replica microbatch configuration.
type IngestionSettings struct {
	// Size limits the collected batch.
	Size int `json:"size"`
	// Delay bounds collection after the first request.
	Delay time.Duration `json:"delay_ns"`
	// Workers limits concurrent batches.
	Workers int `json:"workers"`
	// QueueSize limits waiting requests.
	QueueSize int `json:"queue_size"`
}

// Report stores a completed, verified benchmark and its diagnostics.
type Report struct {
	// Burst records dispatch and drain timing.
	Burst *load.BurstStats `json:"burst,omitempty"`
	// Client records measured load-worker resources and HTTP connection observations.
	Client *load.ClientStats `json:"client,omitempty"`
	// SchemaVersion identifies the JSON contract.
	SchemaVersion int `json:"schema_version"`
	// Revision identifies the checked-out Echo source revision, if available.
	Revision string `json:"revision"`
	// Topology identifies the deployment layout when reported by the fixture.
	Topology string `json:"topology,omitempty"`
	// ProcessCount records the total number of Echo processes.
	ProcessCount int `json:"process_count,omitempty"`
	// CPUsPerProcess records the Docker CPU limit per Echo process.
	CPUsPerProcess string `json:"cpus_per_process,omitempty"`
	// MemoryPerProcess records the Docker memory limit per Echo process.
	MemoryPerProcess string `json:"memory_per_process,omitempty"`
	// SchedulerBatchSize records the configured candidate limit; older reports omit it.
	SchedulerBatchSize int `json:"scheduler_batch_size,omitempty"`
	// Ingestion records optional per-replica batching; nil denotes synchronous ingestion.
	Ingestion *IngestionSettings `json:"ingestion,omitempty"`
	// Profile identifies an optional runtime capture; nil denotes an unprofiled run.
	Profile *Profile `json:"profile,omitempty"`
	// Workload records comparable settings.
	Workload Workload `json:"workload"`
	// ElapsedSeconds includes the final request drain.
	ElapsedSeconds float64 `json:"elapsed_seconds"`
	// MeasurementStartedAt anchors optional per-second acknowledgement counts to UTC.
	MeasurementStartedAt *time.Time `json:"measurement_started_at,omitempty"`
	// SuccessfulPerSecond counts completed successful requests in consecutive one-second buckets, including drain.
	SuccessfulPerSecond []int64 `json:"successful_per_second,omitempty"`
	// Successful is the number of acknowledged pings.
	Successful int64 `json:"successful"`
	// Failed is the number of unsuccessful requests.
	Failed int64 `json:"failed"`
	// Committed is the delta of the committed ping counter.
	Committed int64 `json:"committed"`
	// PingsPerSecond is successful throughput over elapsed time.
	PingsPerSecond float64 `json:"pings_per_second"`
	// LatencyMillis stores successful nearest-rank percentiles in millisecond buckets.
	LatencyMillis map[string]float64 `json:"latency_ms"`
	// Counters stores measured counter and histogram sum/count deltas.
	Counters map[string]float64 `json:"counter_deltas"`
	// PingHistory records retained and pruned ping counts across measurement.
	PingHistory *PingHistoryChange `json:"ping_history,omitempty"`
	// Storage measures physical database allocation and WAL insertion growth.
	Storage *StorageGrowth `json:"storage,omitempty"`
	// Postgres contains measured PostgreSQL WAL, checkpoint and relation diagnostics.
	Postgres *PostgresDiagnostics `json:"postgres,omitempty"`
	// Extended contains optional statement, wait-event and CPU diagnostics.
	Extended *ExtendedDiagnostics `json:"extended_diagnostics,omitempty"`
	// Outage records verified mass-outage processing when requested.
	Outage *OutageResult `json:"outage,omitempty"`
	// ReplicaAcknowledgements records verified request counts in listener order.
	ReplicaAcknowledgements []int64 `json:"replica_acknowledgements,omitempty"`
	// Resources holds sampled Docker resource usage by container role.
	Resources map[string]ResourceUsage `json:"resources,omitempty"`
}

// PingHistoryCounts accounts for retained, pruned and overwritten ordinary pings.
type PingHistoryCounts struct {
	// Retained counts physical ordinary ping events visible at the snapshot.
	Retained int64 `json:"retained"`
	// Overwritten counts replaced logical pings in a ring since seeding.
	Overwritten int64 `json:"overwritten,omitempty"`
	// Pruned counts events removed by maintenance since schema upgrade.
	Pruned int64 `json:"pruned"`
	// Excess sums rows above each individual signal limit in compact snapshots.
	Excess *int64 `json:"excess,omitempty"`
	// Expired counts retained ordinary pings past the age cutoff in age-retention experiments.
	Expired *int64 `json:"expired,omitempty"`
}

// Total returns the number of recorded pings accounted for by both counts.
func (c PingHistoryCounts) Total() int64 { return c.Retained + c.Pruned + c.Overwritten }

// PingHistoryChange records the storage population at both measurement boundaries.
type PingHistoryChange struct {
	// Before excludes the measured workload.
	Before PingHistoryCounts `json:"before"`
	// After includes the measured workload and any concurrent pruning.
	After PingHistoryCounts `json:"after"`
}

// StorageGrowth records the database size change and WAL insertion bytes across the measured phase.
type StorageGrowth struct {
	// DatabaseBytes is the signed physical database size difference.
	DatabaseBytes int64 `json:"database_bytes"`
	// WALBytes is the WAL insertion position difference.
	WALBytes int64 `json:"wal_bytes"`
}

// ResourceUsage summarizes sampled container usage, not an exact lifetime peak or integrated CPU measurement.
type ResourceUsage struct {
	// Samples counts completed resource observations.
	Samples int `json:"samples"`
	// MeanCPUPercent is the arithmetic mean of sampled Docker CPU percentages.
	MeanCPUPercent float64 `json:"mean_cpu_percent"`
	// PeakCPUPercent is the largest sampled Docker CPU percentage.
	PeakCPUPercent float64 `json:"peak_cpu_percent"`
	// PeakMemoryBytes is the largest sampled Docker memory usage in bytes.
	PeakMemoryBytes int64 `json:"peak_memory_bytes"`
}

// TableSnapshot contains cumulative activity and instantaneous relation sizes.
type TableSnapshot struct {
	// Reset identifies the last reset when supported by the server.
	Reset string `json:"reset,omitempty"`
	// Counters contains cumulative tuple and maintenance activity.
	Counters map[string]float64 `json:"counters"`
	// LiveTuples is PostgreSQL's estimated live row count.
	LiveTuples int64 `json:"live_tuples"`
	// DeadTuples is PostgreSQL's estimated dead row count.
	DeadTuples int64 `json:"dead_tuples"`
	// HeapBytes measures the main relation fork.
	HeapBytes int64 `json:"heap_bytes"`
	// TableBytes includes table auxiliary forks and TOAST, excluding indexes of the main table.
	TableBytes int64 `json:"table_bytes"`
	// IndexBytes measures all indexes of the main table.
	IndexBytes int64 `json:"index_bytes"`
	// TotalBytes measures the table and associated storage.
	TotalBytes int64 `json:"total_bytes"`
	// Indexes contains individual index main-fork sizes.
	Indexes map[string]int64 `json:"indexes"`
}

// PostgresDiagnostics records measured counter deltas and relation observations before and after load.
type PostgresDiagnostics struct {
	// Settings contains the effective server configuration throughout the measurement.
	Settings map[string]string `json:"settings"`
	// Counters contains WAL and checkpoint deltas, with time measured in milliseconds.
	Counters map[string]float64 `json:"counter_deltas"`
	// Tables contains per-table measured activity and allocation changes.
	Tables map[string]PostgresTableDiagnostics `json:"tables"`
}

// PostgresTableDiagnostics separates cumulative activity from instantaneous row and size observations.
type PostgresTableDiagnostics struct {
	// Counters contains measured tuple and maintenance activity.
	Counters map[string]float64 `json:"counter_deltas"`
	// Before contains estimated row counts and absolute sizes at the initial boundary.
	Before TableSnapshot `json:"before"`
	// After contains estimated row counts and absolute sizes at the final boundary.
	After TableSnapshot `json:"after"`
}

// OutageResult records externally observed committed progress, including fixture admission and sampling overhead.
type OutageResult struct {
	// Signals counts signals observed in the committed missing state.
	Signals int `json:"signals"`
	// AdmissionSeconds includes the bulk update transaction and Docker command overhead.
	AdmissionSeconds float64 `json:"admission_seconds"`
	// CompletionSeconds measures from admission start until all missing states are observed.
	CompletionSeconds float64 `json:"completion_seconds"`
	// PeakLagSeconds is the maximum sampled outstanding deadline age, not an exact maximum.
	PeakLagSeconds float64 `json:"peak_lag_seconds"`
}

// ProcessingSeconds returns the observed interval after admission returns, including polling overhead.
func (r OutageResult) ProcessingSeconds() float64 {
	return r.CompletionSeconds - r.AdmissionSeconds
}

// verified rejects missing or inconsistent outage measurements.
func (r *OutageResult) verified(expected int) bool {
	return r != nil && r.Signals == expected && r.AdmissionSeconds > 0 &&
		r.CompletionSeconds >= r.AdmissionSeconds && r.PeakLagSeconds >= 0 &&
		!math.IsInf(r.CompletionSeconds, 0) && !math.IsInf(r.PeakLagSeconds, 0)
}

// verifiedOutage checks the saved observation against the committed scheduler counter.
func (r Report) verifiedOutage() bool {
	return r.Outage.verified(r.Workload.OutageSignals) &&
		r.Counters["echo_scheduler_processed_signals_total"] == float64(r.Workload.OutageSignals)
}
