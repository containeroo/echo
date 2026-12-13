package compare

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/containeroo/echo/test/benchmark/internal/metrics"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

// Compare prints measured values and relative changes for comparable successful runs.
func Compare(output io.Writer, baseline, candidate benchreport.Report) error {
	if !compatibleWorkloads(baseline.Workload, candidate.Workload) {
		return errors.New("benchmark workloads differ (signal count, outage count, concurrency, " +
			"duration, warmup, seeded history, PostgreSQL image or platform)")
	}
	_, _ = fmt.Fprintf(
		output,
		"Baseline: %s (%d ingestion listeners) | Candidate: %s (%d ingestion listeners)\n",
		baseline.Revision,
		max(1, len(baseline.ReplicaAcknowledgements)),
		candidate.Revision,
		max(1, len(candidate.ReplicaAcknowledgements)),
	)
	if baseline.Topology != "" || candidate.Topology != "" {
		_, _ = fmt.Fprintf(output, "Layouts: %s (%d processes, CPU %s, memory %s per process) | %s (%d processes, CPU %s, memory %s per process)\n",
			baseline.Topology, baseline.ProcessCount, baseline.CPUsPerProcess, baseline.MemoryPerProcess,
			candidate.Topology, candidate.ProcessCount, candidate.CPUsPerProcess, candidate.MemoryPerProcess)
		if baseline.ProcessCount != candidate.ProcessCount || baseline.CPUsPerProcess != candidate.CPUsPerProcess || baseline.MemoryPerProcess != candidate.MemoryPerProcess || baseline.CPUsPerProcess == "" || baseline.MemoryPerProcess == "" {
			_, _ = fmt.Fprintln(output, "Resource budgets differ or are unspecified; compare with care.")
		}
	}
	compareConnectionBudgets(output, baseline.Workload.DatabaseConnections, candidate.Workload.DatabaseConnections)
	compareDiagnosticMode(output, baseline.Extended, candidate.Extended)
	compareProfiling(output, baseline.Profile, candidate.Profile)
	comparePlannerDiagnostics(output, baseline.Workload, candidate.Workload)
	compareHistoryModels(output, baseline.Workload, candidate.Workload)
	compareEventAgeIndex(output, baseline.Workload, candidate.Workload)
	compareIngestion(output, baseline, candidate)
	_, _ = fmt.Fprintf(output, "%-58s %14s %14s %12s\n", "Metric", "Baseline", "Candidate", "Change")
	compareValue(output, "Pings/sec", baseline.PingsPerSecond, candidate.PingsPerSecond)
	for _, key := range []string{"p50", "p95", "p99"} {
		compareOptional(output, "Latency "+key+" (ms)", key, baseline.LatencyMillis, candidate.LatencyMillis)
	}
	if baseline.Storage != nil && candidate.Storage != nil {
		compareValue(
			output,
			"Database bytes/ping",
			float64(baseline.Storage.DatabaseBytes)/float64(baseline.Successful),
			float64(candidate.Storage.DatabaseBytes)/float64(candidate.Successful),
		)
		compareValue(
			output,
			"WAL bytes/ping",
			float64(baseline.Storage.WALBytes)/float64(baseline.Successful),
			float64(candidate.Storage.WALBytes)/float64(candidate.Successful),
		)
	}
	if baseline.Outage != nil && candidate.Outage != nil {
		compareValue(output, "Outage admission (s)", baseline.Outage.AdmissionSeconds, candidate.Outage.AdmissionSeconds)
		compareValue(
			output,
			"Outage completion observed (s)",
			baseline.Outage.CompletionSeconds,
			candidate.Outage.CompletionSeconds,
		)
		compareValue(
			output,
			"Peak sampled outstanding outage lag (s)",
			baseline.Outage.PeakLagSeconds,
			candidate.Outage.PeakLagSeconds,
		)
	}
	compareExpiredHistory(output, baseline, candidate)
	compareDerived(output, baseline, candidate)
	compareResources(output, baseline, candidate)
	compareIntegratedCPU(output, baseline, candidate)
	compareCounters(output, baseline, candidate)
	comparePostgres(output, baseline, candidate)
	return nil
}

// compatibleWorkloads reports whether both runs used the same load and database environment.
func compatibleWorkloads(baseline, candidate benchreport.Workload) bool {
	// Pool limits describe deployment resources and may intentionally differ in scaling experiments.
	baseline.DatabaseConnections = 0
	candidate.DatabaseConnections = 0
	// These are diagnostic interventions, not changes to the generated request workload.
	baseline.AnalyzeAfterWarmup = false
	candidate.AnalyzeAfterWarmup = false
	baseline.ExplainSampleRate = 0
	candidate.ExplainSampleRate = 0

	baseline.HistoryModel, candidate.HistoryModel = "", ""
	baseline.EventAgeIndex, candidate.EventAgeIndex = "", ""
	baseline.PingHistoryLimit, candidate.PingHistoryLimit = 0, 0
	return baseline == candidate
}

// compareHistoryModels identifies retention and storage changes that may intentionally differ.
func compareHistoryModels(output io.Writer, baseline, candidate benchreport.Workload) {
	if baseline.HistoryModel != candidate.HistoryModel {
		_, _ = fmt.Fprintln(output, "History storage models differ; compare as a history optimization experiment.")
	}
	if baseline.PingHistoryLimit != candidate.PingHistoryLimit {
		_, _ = fmt.Fprintf(output, "Ping retention limits differ: %d vs %d (0 disables fixture cleanup).\n", baseline.PingHistoryLimit, candidate.PingHistoryLimit)
	}
}

// compareConnectionBudgets reports configured pool limits and warns about unequal or unknown budgets.
func compareConnectionBudgets(output io.Writer, baseline, candidate int) {
	_, _ = fmt.Fprintf(output, "Database connection budgets: %d vs %d (0 = unspecified)\n", baseline, candidate)
	if baseline != candidate || baseline == 0 {
		_, _ = fmt.Fprintln(output, "Database connection budgets differ or are unspecified; compare with care.")
	}
}

// compareResources compares observed CPU and memory when both reports contain resource samples.
func compareResources(output io.Writer, baseline, candidate benchreport.Report) {
	for _, role := range []string{"echo", "postgres"} {
		first, ok := baseline.Resources[role]
		last, exists := candidate.Resources[role]
		if !ok || !exists {
			continue
		}
		compareValue(output, role+" mean sampled CPU (%)", first.MeanCPUPercent, last.MeanCPUPercent)
		compareValue(output, role+" peak sampled CPU (%)", first.PeakCPUPercent, last.PeakCPUPercent)
		compareValue(
			output,
			role+" peak sampled memory (MiB)",
			float64(first.PeakMemoryBytes)/1048576,
			float64(last.PeakMemoryBytes)/1048576,
		)
	}
}

// compareCounters compares shared counters as rates rather than totals affected by drain times.
func compareCounters(output io.Writer, baseline, candidate benchreport.Report) {
	for _, key := range slices.Sorted(maps.Keys(baseline.Counters)) {
		if value, ok := candidate.Counters[key]; ok {
			compareValue(output, key+" /s", baseline.Counters[key]/baseline.ElapsedSeconds, value/candidate.ElapsedSeconds)
		}
	}
}

// compareDerived prints average latency and contention ratios calculated from matching counters.
func compareDerived(output io.Writer, baseline, candidate benchreport.Report) {
	ratios := []metrics.Derived{
		metrics.SchedulerCycle,
		metrics.SchedulerDeadline,
		metrics.PoolAcquisition,
		metrics.PoolContention,
	}
	for _, ratio := range ratios {
		first, ok := ratio.Value(baseline.Counters)
		last, exists := ratio.Value(candidate.Counters)
		if ok && exists {
			compareValue(output, ratio.Label, first, last)
		}
	}
}

// compareOptional compares a metric only when both reports contain it.
func compareOptional(output io.Writer, label, key string, baseline, candidate map[string]float64) {
	first, ok := baseline[key]
	last, exists := candidate[key]
	if ok && exists {
		compareValue(output, label, first, last)
	}
}

// compareValue reports an absolute pair and a relative change when the baseline is nonzero.
func compareValue(output io.Writer, label string, baseline, candidate float64) {
	change := "n/a"
	if baseline != 0 {
		change = fmt.Sprintf("%+.1f%%", (candidate/baseline-1)*100)
	}
	_, _ = fmt.Fprintf(output, "%-58s %14.3f %14.3f %12s\n", label, baseline, candidate, change)
}

// comparePlannerDiagnostics warns when either run changes planner statistics or instruments live queries.
func comparePlannerDiagnostics(output io.Writer, baseline, candidate benchreport.Workload) {
	if baseline.AnalyzeAfterWarmup != candidate.AnalyzeAfterWarmup {
		_, _ = fmt.Fprintln(output, "Post-warmup ANALYZE settings differ; compare as a planner experiment.")
	}
	if baseline.ExplainSampleRate > 0 || candidate.ExplainSampleRate > 0 {
		_, _ = fmt.Fprintf(output, "Live plan sampling fractions: %g vs %g; instrumentation affects throughput.\n", baseline.ExplainSampleRate, candidate.ExplainSampleRate)
	}
}

// compareIngestion prints the fixture settings and the observed candidate batch efficiency.
func compareIngestion(output io.Writer, baseline, candidate benchreport.Report) {
	if baseline.Ingestion == nil && candidate.Ingestion == nil {
		return
	}
	_, _ = fmt.Fprintf(output, "Ingestion: %s vs %s\n", ingestionDescription(baseline.Ingestion), ingestionDescription(candidate.Ingestion))
	for _, entry := range []struct {
		label  string
		report benchreport.Report
	}{{"Baseline", baseline}, {"Candidate", candidate}} {
		if entry.report.Ingestion == nil {
			continue
		}
		if size, ok := metrics.Ratio(entry.report.Counters, "echo_ingestion_batch_size_sum", "echo_ingestion_batch_size_count"); ok {
			_, _ = fmt.Fprintf(output, "%s mean collected batch size: %.2f\n", entry.label, size)
		}
	}
}

// ingestionDescription formats the configured per-replica batch settings.
func ingestionDescription(config *benchreport.IngestionSettings) string {
	if config == nil {
		return "synchronous"
	}
	return fmt.Sprintf("size=%d delay=%s workers=%d queue=%d", config.Size, config.Delay, config.Workers, config.QueueSize)
}

// compareProfiling warns when sampling overhead makes the results diagnostic rather than throughput baselines.
func compareProfiling(output io.Writer, baseline, candidate *benchreport.Profile) {
	if baseline != nil || candidate != nil {
		_, _ = fmt.Fprintln(output, "Runtime profiling was enabled in at least one run; do not use profiled runs as throughput baselines.")
	}
}
