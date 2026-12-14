package compare

import (
	"fmt"
	"maps"
	"slices"

	"github.com/containeroo/echo/test/benchmark/internal/metrics"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

// compareDiagnosticMode warns when instrumentation overhead may differ between runs.
func (c *comparison) compareDiagnosticMode(baseline, candidate *benchreport.ExtendedDiagnostics) {
	if baseline == nil && candidate == nil {
		return
	}
	if baseline == nil || candidate == nil || baseline.Interval != candidate.Interval {
		c.output.Println("Extended diagnostic settings differ; compare throughput with care.")
	}
}

// compareIntegratedCPU compares actual PostgreSQL CPU counters when both reports provide them.
func (c *comparison) compareIntegratedCPU(baseline, candidate benchreport.Report) {
	if baseline.Extended == nil || candidate.Extended == nil {
		return
	}
	first, last := baseline.Extended.CPU, candidate.Extended.CPU
	if first.ElapsedSeconds <= 0 || last.ElapsedSeconds <= 0 {
		return
	}
	c.compareValue("PostgreSQL integrated CPU (%)", first.MeanPercent(), last.MeanPercent())
	c.compareValue("PostgreSQL CPU milliseconds/ping", float64(first.UsageMicros)/1000/float64(baseline.Successful), float64(last.UsageMicros)/1000/float64(candidate.Successful))
	c.compareValue("PostgreSQL throttled periods/s", float64(first.ThrottledPeriods)/first.ElapsedSeconds, float64(last.ThrottledPeriods)/last.ElapsedSeconds)
}

// compareResources compares observed CPU and memory when both reports contain resource samples.
func (c *comparison) compareResources(baseline, candidate benchreport.Report) {
	for _, role := range []string{"echo", "postgres"} {
		first, ok := baseline.Resources[role]
		last, exists := candidate.Resources[role]
		if !ok || !exists {
			continue
		}
		c.compareValue(role+" mean sampled CPU (%)", first.MeanCPUPercent, last.MeanCPUPercent)
		c.compareValue(role+" peak sampled CPU (%)", first.PeakCPUPercent, last.PeakCPUPercent)
		c.compareValue(
			role+" peak sampled memory (MiB)",
			float64(first.PeakMemoryBytes)/1048576,
			float64(last.PeakMemoryBytes)/1048576,
		)
	}
}

// compareCounters compares shared counters as rates rather than totals affected by drain times.
func (c *comparison) compareCounters(baseline, candidate benchreport.Report) {
	for _, key := range slices.Sorted(maps.Keys(baseline.Counters)) {
		if value, ok := candidate.Counters[key]; ok {
			c.compareValue(key+" /s", baseline.Counters[key]/baseline.ElapsedSeconds, value/candidate.ElapsedSeconds)
		}
	}
}

// compareDerived prints average latency and contention ratios calculated from matching counters.
func (c *comparison) compareDerived(baseline, candidate benchreport.Report) {
	ratios := []metrics.Derived{
		metrics.IngestionFallback,
		metrics.IngestionBatchDuration,
		metrics.SchedulerCycle,
		metrics.SchedulerDeadline,
		metrics.PoolAcquisition,
		metrics.PoolContention,
	}
	for _, ratio := range ratios {
		first, ok := ratio.Value(baseline.Counters)
		last, exists := ratio.Value(candidate.Counters)
		if ok && exists {
			c.compareValue(ratio.Label, first, last)
		}
	}
}

// compareNewFallbackCounters displays reason attribution even when one report predates the instrumentation.
func (c *comparison) compareNewFallbackCounters(baseline, candidate benchreport.Report) {
	for _, key := range metrics.FallbackReasonCounters {
		first, before := baseline.Counters[key]
		last, after := candidate.Counters[key]
		if before == after {
			continue
		}
		baselineRate, candidateRate := "n/a", "n/a"
		if before {
			baselineRate = fmt.Sprintf("%.3f", first/baseline.ElapsedSeconds)
		}
		if after {
			candidateRate = fmt.Sprintf("%.3f", last/candidate.ElapsedSeconds)
		}
		c.output.Printf("%-58s %14s %14s %12s\n", key+" /s", baselineRate, candidateRate, "n/a")
	}
}
