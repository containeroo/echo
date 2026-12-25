// Package compare compares verified benchmark reports.
package compare

import (
	"errors"
	"fmt"
	"io"

	"github.com/containeroo/echo/test/benchmark/internal/metrics"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

// comparison renders one comparison using a shared error-aware writer.
type comparison struct {
	output *benchreport.Writer // Destination for the comparison report.
}

// Compare prints measured values and relative changes for comparable successful runs.
func Compare(output io.Writer, baseline, candidate benchreport.Report) error {
	if !compatibleWorkloads(baseline.Workload, candidate.Workload) {
		return errors.New("benchmark workloads differ (signal count, outage count, " +
			"duration, warmup, seeded history or PostgreSQL image)")
	}
	c := &comparison{
		output: benchreport.NewWriter(output),
	}

	c.compareDeployment(baseline, candidate)
	c.compareClientEnvironment(baseline.Workload, candidate.Workload)
	c.compareConnectionBudgets(baseline.Workload.DatabaseConnections, candidate.Workload.DatabaseConnections)
	c.compareDiagnosticMode(baseline.Extended, candidate.Extended)
	c.compareProfiling(baseline.Profile, candidate.Profile)
	c.comparePlannerDiagnostics(baseline.Workload, candidate.Workload)
	c.compareHistoryModels(baseline.Workload, candidate.Workload)
	c.compareEventAgeIndex(baseline.Workload, candidate.Workload)
	c.compareIngestion(baseline, candidate)
	c.compareSchedulerBatchSize(baseline.SchedulerBatchSize, candidate.SchedulerBatchSize)
	c.output.Printf("%-58s %14s %14s %12s\n", "Metric", "Baseline", "Candidate", "Change")
	c.compareValue("Pings/sec", baseline.PingsPerSecond, candidate.PingsPerSecond)
	firstRate, firstOK := baseline.FinalFiveMinutes()
	lastRate, lastOK := candidate.FinalFiveMinutes()
	if firstOK && lastOK {
		c.compareValue("Pings/sec in final five minutes", firstRate, lastRate)
	}
	for _, key := range []string{"p50", "p95", "p99"} {
		c.compareOptional("Latency "+key+" (ms)", key, baseline.LatencyMillis, candidate.LatencyMillis)
	}
	c.compareStorage(baseline, candidate)
	c.compareOutage(baseline, candidate)
	c.compareExpiredHistory(baseline, candidate)
	c.compareDerived(baseline, candidate)
	c.compareResources(baseline, candidate)
	c.compareIntegratedCPU(baseline, candidate)
	c.compareLoadClient(baseline, candidate)
	c.compareCounters(baseline, candidate)
	c.compareNewFallbackCounters(baseline, candidate)
	c.comparePostgres(baseline, candidate)

	return c.output.Err()
}

// compareOptional compares a metric only when both reports contain it.
func (c *comparison) compareOptional(label, key string, baseline, candidate map[string]float64) {
	first, ok := baseline[key]
	last, exists := candidate[key]

	if ok && exists {
		c.compareValue(label, first, last)
	}
}

// compareValue reports an absolute pair and a relative change when the baseline is nonzero.
func (c *comparison) compareValue(label string, baseline, candidate float64) {
	change := "n/a"
	if baseline != 0 {
		change = fmt.Sprintf("%+.1f%%", (candidate/baseline-1)*100)
	}
	c.output.Printf("%-58s %14.3f %14.3f %12s\n", label, baseline, candidate, change)
}

// compareStorage normalizes allocation and WAL growth by successful requests.
func (c *comparison) compareStorage(baseline, candidate benchreport.Report) {
	if baseline.Storage != nil && candidate.Storage != nil {
		c.compareValue(
			"Database bytes/ping",
			float64(baseline.Storage.DatabaseBytes)/float64(baseline.Successful),
			float64(candidate.Storage.DatabaseBytes)/float64(candidate.Successful),
		)
		c.compareValue(
			"WAL bytes/ping",
			float64(baseline.Storage.WALBytes)/float64(baseline.Successful),
			float64(candidate.Storage.WALBytes)/float64(candidate.Successful),
		)
	}
}

// compareOutage reports scheduler admission, completion and sampled lag when both runs include an outage.
func (c *comparison) compareOutage(baseline, candidate benchreport.Report) {
	if baseline.Outage != nil && candidate.Outage != nil {
		c.compareValue("Outage admission (s)", baseline.Outage.AdmissionSeconds, candidate.Outage.AdmissionSeconds)
		c.compareValue("Outage processing observed (s)", baseline.Outage.ProcessingSeconds(), candidate.Outage.ProcessingSeconds())
		c.compareValue(
			"Outage completion observed (s)",
			baseline.Outage.CompletionSeconds,
			candidate.Outage.CompletionSeconds,
		)
		c.compareValue(
			"Peak sampled outstanding outage lag (s)",
			baseline.Outage.PeakLagSeconds,
			candidate.Outage.PeakLagSeconds,
		)
	}
}

// compareSchedulerBatchSize prints the configured limits without guessing older reports' settings.
func (c *comparison) compareSchedulerBatchSize(baseline, candidate int) {
	if baseline == 0 && candidate == 0 {
		return
	}
	c.output.Printf("Scheduler batch size: %d vs %d (0 = unspecified)\n", baseline, candidate)
}

// compareRatio compares ratios only if both reports contain nonzero denominators.
func (c *comparison) compareRatio(label string, before, after map[string]float64, ratio metrics.Derived) {
	first, ok := ratio.Value(before)
	last, exists := ratio.Value(after)
	if ok && exists {
		c.compareValue(label, first, last)
	}
}
