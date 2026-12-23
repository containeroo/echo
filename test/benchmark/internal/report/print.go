package report

import (
	"maps"
	"slices"

	"github.com/containeroo/echo/test/benchmark/internal/metrics"
)

// PrintDiagnostics summarizes available metrics and retains output errors in the supplied writer.
func (r Report) PrintDiagnostics(output *Writer) {
	if r.SchedulerBatchSize > 0 {
		output.Printf("Scheduler batch size: %d\n", r.SchedulerBatchSize)
	}
	if r.Outage != nil {
		output.Printf("Outage: %d signals committed missing | admission %.3fs | "+
			"processing observed %.3fs after admission | completion observed %.3fs after admission started | max sampled outstanding lag %.3fs\n",
			r.Outage.Signals,
			r.Outage.AdmissionSeconds,
			r.Outage.ProcessingSeconds(),
			r.Outage.CompletionSeconds,
			r.Outage.PeakLagSeconds,
		)
	}
	output.Println("\nMeasured-window diagnostics (scrape and drain boundaries included):")
	for _, key := range metrics.DiagnosticCounters {
		if value, ok := r.Counters[key]; ok {
			output.Printf("  %s: %.6g\n", key, value)
		}
	}
	printAverage(output, r.Counters, metrics.PoolAcquisition.Label, metrics.PoolAcquisition)
	printAverage(output, r.Counters, "Acquires encountering empty pool (%)", metrics.PoolContention)
	printAverage(output, r.Counters, metrics.SchedulerCycle.Label, metrics.SchedulerCycle)
	printAverage(output, r.Counters, metrics.SchedulerDeadline.Label, metrics.SchedulerDeadline)
	r.printHistoryDiagnostics(output)
	if r.Storage != nil {
		output.Printf(
			"Database growth: %d bytes (%.1f B/ping)\n",
			r.Storage.DatabaseBytes,
			float64(r.Storage.DatabaseBytes)/float64(r.Successful),
		)
		output.Printf(
			"WAL generated:   %d bytes (%.1f B/ping)\n",
			r.Storage.WALBytes,
			float64(r.Storage.WALBytes)/float64(r.Successful),
		)
	}
	if r.Postgres != nil {
		r.Postgres.print(output)
	}
	if r.Extended != nil {
		r.Extended.print(output)
		r.PrintStatementWAL(output)
	}
	for _, role := range []string{"echo", "postgres"} {
		if sample, ok := r.Resources[role]; ok {
			output.Printf(
				"%s: mean sampled CPU %.1f%%, peak sampled CPU %.1f%%, peak sampled memory %.1f MiB (%d samples)\n",
				role,
				sample.MeanCPUPercent,
				sample.PeakCPUPercent,
				float64(sample.PeakMemoryBytes)/(1024*1024),
				sample.Samples,
			)
			continue
		}
		if r.Storage != nil {
			output.Printf("%s: no completed resource samples\n", role)
		}
	}
}

// printAverage formats a ratio only when both counters are available.
func printAverage(output *Writer, counters map[string]float64, label string, metric metrics.Derived) {
	if ratio, ok := metric.Value(counters); ok {
		output.Printf("%s: %.3f\n", label, ratio)
	}
}

// print writes measured PostgreSQL statistics and a concise per-table activity summary.
func (p PostgresDiagnostics) print(output *Writer) {
	output.Println("\nPostgreSQL settings:")
	for _, key := range slices.Sorted(maps.Keys(p.Settings)) {
		output.Printf("  %s: %s\n", key, p.Settings[key])
	}
	output.Println("PostgreSQL statistics deltas (asynchronously published):")
	for _, key := range slices.Sorted(maps.Keys(p.Counters)) {
		output.Printf("  %s: %.3f\n", key, p.Counters[key])
	}
	printAverage(output, p.Counters, metrics.WALFullPageImages.Label, metrics.WALFullPageImages)
	printWALTimings(output, p.Counters)
	output.Println("PostgreSQL table activity (row estimates and allocation at boundaries):")
	for _, name := range slices.Sorted(maps.Keys(p.Tables)) {
		table := p.Tables[name]
		output.Printf("  %s: inserts %.0f, updates %.0f, deletes %.0f, autovacuums %.0f, "+
			"live %d -> %d, dead %d -> %d, table/index growth %d/%d bytes\n",
			name,
			table.Counters["n_tup_ins"],
			table.Counters["n_tup_upd"],
			table.Counters["n_tup_del"],
			table.Counters["autovacuum_count"],
			table.Before.LiveTuples, table.After.LiveTuples,
			table.Before.DeadTuples, table.After.DeadTuples,
			table.After.TableBytes-table.Before.TableBytes,
			table.After.IndexBytes-table.Before.IndexBytes,
		)
		printAverage(output, table.Counters, "    "+metrics.HOTUpdates.Label, metrics.HOTUpdates)
	}
}

// printHistoryDiagnostics reports retained and removed pings during the measured window.
func (r Report) printHistoryDiagnostics(output *Writer) {
	if r.PingHistory != nil {
		output.Printf(
			"Retained ping events: %d -> %d | pruned during measurement: %d\n",
			r.PingHistory.Before.Retained, r.PingHistory.After.Retained,
			r.PingHistory.After.Pruned-r.PingHistory.Before.Pruned)
		if r.PingHistory.After.Overwritten > 0 {
			output.Printf("Overwritten pings: %d\n", r.PingHistory.After.Overwritten-r.PingHistory.Before.Overwritten)
		}
	}
}
