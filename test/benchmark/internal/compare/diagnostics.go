package compare

import (
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/containeroo/echo/test/benchmark/internal/metrics"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

// compareDiagnosticMode warns when instrumentation overhead may differ between runs.
func compareDiagnosticMode(output io.Writer, baseline, candidate *benchreport.ExtendedDiagnostics) {
	if baseline == nil && candidate == nil {
		return
	}
	if baseline == nil || candidate == nil || baseline.Interval != candidate.Interval {
		_, _ = fmt.Fprintln(output, "Extended diagnostic settings differ; compare throughput with care.")
	}
}

// compareIntegratedCPU compares actual PostgreSQL CPU counters when both reports provide them.
func compareIntegratedCPU(output io.Writer, baseline, candidate benchreport.Report) {
	if baseline.Extended == nil || candidate.Extended == nil {
		return
	}
	first, last := baseline.Extended.CPU, candidate.Extended.CPU
	if first.ElapsedSeconds <= 0 || last.ElapsedSeconds <= 0 {
		return
	}
	compareValue(output, "PostgreSQL integrated CPU (%)", first.MeanPercent(), last.MeanPercent())
	compareValue(output, "PostgreSQL CPU milliseconds/ping", float64(first.UsageMicros)/1000/float64(baseline.Successful), float64(last.UsageMicros)/1000/float64(candidate.Successful))
	compareValue(output, "PostgreSQL throttled periods/s", float64(first.ThrottledPeriods)/first.ElapsedSeconds, float64(last.ThrottledPeriods)/last.ElapsedSeconds)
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
			compareValue(output, ratio.Label, first, last)
		}
	}
}

// compareNewFallbackCounters displays reason attribution even when one report predates the instrumentation.
func compareNewFallbackCounters(output io.Writer, baseline, candidate benchreport.Report) {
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
		_, _ = fmt.Fprintf(output, "%-58s %14s %14s %12s\n", key+" /s", baselineRate, candidateRate, "n/a")
	}
}
