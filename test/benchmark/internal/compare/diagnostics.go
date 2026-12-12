package compare

import (
	"fmt"
	"io"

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
