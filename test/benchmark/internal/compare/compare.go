package compare

import (
	"errors"
	"fmt"
	"io"

	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

// Compare prints measured values and relative changes for comparable successful runs.
func Compare(output io.Writer, baseline, candidate benchreport.Report) error {
	if !compatibleWorkloads(baseline.Workload, candidate.Workload) {
		return errors.New("benchmark workloads differ (signal count, outage count, " +
			"duration, warmup, seeded history or PostgreSQL image)")
	}
	compareDeployment(output, baseline, candidate)
	compareClientEnvironment(output, baseline.Workload, candidate.Workload)
	compareConnectionBudgets(output, baseline.Workload.DatabaseConnections, candidate.Workload.DatabaseConnections)
	compareDiagnosticMode(output, baseline.Extended, candidate.Extended)
	compareProfiling(output, baseline.Profile, candidate.Profile)
	comparePlannerDiagnostics(output, baseline.Workload, candidate.Workload)
	compareHistoryModels(output, baseline.Workload, candidate.Workload)
	compareEventAgeIndex(output, baseline.Workload, candidate.Workload)
	compareIngestion(output, baseline, candidate)
	compareSchedulerBatchSize(output, baseline.SchedulerBatchSize, candidate.SchedulerBatchSize)
	_, _ = fmt.Fprintf(output, "%-58s %14s %14s %12s\n", "Metric", "Baseline", "Candidate", "Change")
	compareValue(output, "Pings/sec", baseline.PingsPerSecond, candidate.PingsPerSecond)
	for _, key := range []string{"p50", "p95", "p99"} {
		compareOptional(output, "Latency "+key+" (ms)", key, baseline.LatencyMillis, candidate.LatencyMillis)
	}
	compareStorage(output, baseline, candidate)
	compareOutage(output, baseline, candidate)
	compareExpiredHistory(output, baseline, candidate)
	compareDerived(output, baseline, candidate)
	compareResources(output, baseline, candidate)
	compareIntegratedCPU(output, baseline, candidate)
	compareLoadClient(output, baseline, candidate)
	compareCounters(output, baseline, candidate)
	compareNewFallbackCounters(output, baseline, candidate)
	comparePostgres(output, baseline, candidate)
	return nil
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

// compareStorage normalizes allocation and WAL growth by successful requests.
func compareStorage(output io.Writer, baseline, candidate benchreport.Report) {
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
}

// compareOutage reports scheduler admission, completion and sampled lag when both runs include an outage.
func compareOutage(output io.Writer, baseline, candidate benchreport.Report) {
	if baseline.Outage != nil && candidate.Outage != nil {
		compareValue(output, "Outage admission (s)", baseline.Outage.AdmissionSeconds, candidate.Outage.AdmissionSeconds)
		compareValue(output, "Outage processing observed (s)", baseline.Outage.ProcessingSeconds(), candidate.Outage.ProcessingSeconds())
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
}

// compareSchedulerBatchSize prints the configured limits without guessing older reports' settings.
func compareSchedulerBatchSize(output io.Writer, baseline, candidate int) {
	if baseline == 0 && candidate == 0 {
		return
	}
	_, _ = fmt.Fprintf(output, "Scheduler batch size: %d vs %d (0 = unspecified)\n", baseline, candidate)
}
