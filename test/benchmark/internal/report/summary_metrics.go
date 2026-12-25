package report

import (
	"fmt"

	"github.com/containeroo/echo/test/benchmark/internal/metrics"
)

// ingestionRows displays measured batching efficiency when available.
func (r Report) ingestionRows(output *consoleSections) {
	size, ok := metrics.Ratio(r.Counters, "echo_ingestion_batch_size_sum", "echo_ingestion_batch_size_count")
	if !ok {
		return
	}

	output.section("Ingestion")
	output.row("Mean batch size", fmt.Sprintf("%.2f", size))

	if r.Ingestion != nil && r.Ingestion.Size > 0 {
		output.row("Batch utilization", fmt.Sprintf("%.1f%%", 100*size/float64(r.Ingestion.Size)))
	}

	if r.ElapsedSeconds > 0 {
		output.row("Batches/sec", fmt.Sprintf("%.1f", r.Counters["echo_ingestion_batch_size_count"]/r.ElapsedSeconds))
	}

	if wait, ok := metrics.Ratio(r.Counters, "echo_ingestion_queue_wait_seconds_sum", "echo_ingestion_queue_wait_seconds_count"); ok {
		output.row("Mean queue wait", fmt.Sprintf("%.3f ms", wait*1000))
	}

	if duration, ok := metrics.IngestionBatchDuration.Value(r.Counters); ok {
		output.row("Mean batch duration", fmt.Sprintf("%.3f ms", duration))
	}

	if fallback, ok := metrics.IngestionFallback.Value(r.Counters); ok {
		output.row("Fallback rate", fmt.Sprintf("%.3f%%", fallback))
	}
}

// databaseRows displays available storage, WAL and pool measurements.
func (r Report) databaseRows(output *consoleSections) {
	if r.Postgres == nil && r.Storage == nil && (r.Extended == nil || r.Extended.StatementWAL == nil) {
		return
	}

	output.section("PostgreSQL")
	if r.Storage != nil && r.Committed > 0 {
		output.row("Total WAL per ping", fmt.Sprintf("%.1f B", float64(r.Storage.WALBytes)/float64(r.Committed)))
	}

	if usage, ok := r.Resources["postgres"]; ok && r.PingsPerSecond > 0 {
		output.row("CPU per 1,000 pings", fmt.Sprintf("%.2f ms", usage.MeanCPUPercent*10000/r.PingsPerSecond))
	}

	if contention, ok := metrics.PoolContention.Value(r.Counters); ok {
		output.row("Pool contention", fmt.Sprintf("%.3f%%", contention))
	}

	if r.Postgres == nil {
		return
	}

	if hot, ok := metrics.HOTUpdates.Value(r.Postgres.Tables["public.signal_pings"].Counters); ok {
		output.row("Ping history HOT updates", fmt.Sprintf("%.1f%%", hot))
	}

	if syncs, ok := r.Postgres.Counters["wal_syncs"]; ok && r.ElapsedSeconds > 0 {
		output.row("WAL syncs/sec", fmt.Sprintf("%.1f", syncs/r.ElapsedSeconds))
	}

	if sync, ok := metrics.Ratio(r.Postgres.Counters, "wal_sync_ms", "wal_syncs"); ok {
		output.row("Mean WAL sync", fmt.Sprintf("%.3f ms", sync))
	}
}

// printIngestionSummary renders ingestion measurements independently.
func (r Report) printIngestionSummary(output *Writer) {
	var sections consoleSections
	r.ingestionRows(&sections)
	renderConsole(output, sections)
}
