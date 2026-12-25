// Package metrics reads and evaluates benchmark counters.
package metrics

// Derived describes a scaled ratio of two observed counters.
type Derived struct {
	// Label identifies the ratio in text reports.
	Label string
	// Numerator identifies the accumulated counter.
	Numerator string
	// Denominator identifies the observation count or total.
	Denominator string
	// Scale converts seconds to milliseconds or a fraction to percent.
	Scale float64
}

var (
	// MeanBatchSize measures the average number of requests collected per batch.
	MeanBatchSize = Derived{Label: "Mean batch size", Numerator: "echo_ingestion_batch_size_sum", Denominator: "echo_ingestion_batch_size_count", Scale: 1}
	// MeanQueueWait measures average queue wait in milliseconds.
	MeanQueueWait = Derived{Label: "Mean queue wait (ms)", Numerator: "echo_ingestion_queue_wait_seconds_sum", Denominator: "echo_ingestion_queue_wait_seconds_count", Scale: 1000}
	// WALWriteDuration measures average WAL write latency in milliseconds.
	WALWriteDuration = Derived{Label: "Mean WAL write (ms)", Numerator: "wal_write_ms", Denominator: "wal_writes", Scale: 1}
	// WALSyncDuration measures average WAL synchronization latency in milliseconds.
	WALSyncDuration = Derived{Label: "Mean WAL sync (ms)", Numerator: "wal_sync_ms", Denominator: "wal_syncs", Scale: 1}

	// IngestionFallback measures the proportion of collected requests routed to synchronous processing.
	IngestionFallback = Derived{
		Label:       "Ingestion fallback (%)",
		Numerator:   "echo_ingestion_fallback_pings_total",
		Denominator: "echo_ingestion_batch_size_sum",
		Scale:       100,
	}
	// IngestionBatchDuration measures the average processing time of a collected batch.
	IngestionBatchDuration = Derived{
		Label:       "Mean ingestion batch duration (ms)",
		Numerator:   "echo_ingestion_batch_duration_seconds_sum",
		Denominator: "echo_ingestion_batch_duration_seconds_count",
		Scale:       1000,
	}
	// PoolAcquisition measures mean database pool acquisition latency.
	PoolAcquisition = Derived{
		Label:       "Mean pool acquisition (ms)",
		Numerator:   "echo_db_pool_acquire_duration_seconds_total",
		Denominator: "echo_db_pool_acquires_total",
		Scale:       1000,
	}
	// PoolContention measures the proportion of successful acquisitions that encountered an empty pool.
	PoolContention = Derived{
		Label:       "Successful acquires encountering empty pool (%)",
		Numerator:   "echo_db_pool_empty_acquires_total",
		Denominator: "echo_db_pool_acquires_total",
		Scale:       100,
	}
	// SchedulerCycle measures mean scheduler cycle time.
	SchedulerCycle = Derived{
		Label:       "Mean scheduler cycle (ms)",
		Numerator:   "echo_scheduler_cycle_duration_seconds_sum",
		Denominator: "echo_scheduler_cycle_duration_seconds_count",
		Scale:       1000,
	}
	// SchedulerDeadline measures mean next-deadline lookup time.
	SchedulerDeadline = Derived{
		Label:       "Mean scheduler deadline lookup (ms)",
		Numerator:   "echo_scheduler_deadline_query_duration_seconds_sum",
		Denominator: "echo_scheduler_deadline_query_duration_seconds_count",
		Scale:       1000,
	}
	// WALFullPageImages measures the proportion of WAL bytes attributable to full-page images.
	WALFullPageImages = Derived{
		Label:       "WAL full-page image bytes (%)",
		Numerator:   "wal_fpi_bytes",
		Denominator: "wal_bytes",
		Scale:       100,
	}
	// NewPageUpdates measures the proportion of updates whose new tuple resides on another heap page.
	NewPageUpdates = Derived{
		Label:       "New-page updates (%)",
		Numerator:   "n_tup_newpage_upd",
		Denominator: "n_tup_upd",
		Scale:       100,
	}
	// HOTUpdates measures the proportion of updates that did not require index maintenance.
	HOTUpdates = Derived{
		Label:       "HOT updates (%)",
		Numerator:   "n_tup_hot_upd",
		Denominator: "n_tup_upd",
		Scale:       100,
	}
)

// Value calculates the ratio when both counters exist and the denominator is positive.
func (d Derived) Value(counters map[string]float64) (float64, bool) {
	ratio, ok := Ratio(counters, d.Numerator, d.Denominator)
	return ratio * d.Scale, ok
}
