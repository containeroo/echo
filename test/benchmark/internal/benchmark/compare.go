package benchmark

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
)

// ReadReport loads and validates the supported verified benchmark report format.
func ReadReport(path string) (Report, error) {
	file, err := os.Open(path)
	if err != nil {
		return Report{}, err
	}
	defer file.Close() // nolint:errcheck
	var report Report
	decoder := json.NewDecoder(file)
	if err := decoder.Decode(&report); err != nil {
		return Report{}, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return Report{}, errors.New("unexpected trailing benchmark report data")
	}
	if !report.verified() {
		return Report{}, errors.New("unsupported or unverified benchmark report")
	}
	return report, nil
}

// verified checks the JSON schema and success accounting before comparison.
func (r Report) verified() bool {
	if r.SchemaVersion != reportSchemaVersion || r.Successful <= 0 || r.Failed != 0 || r.Committed != r.Successful {
		return false
	}
	if r.ElapsedSeconds <= 0 || r.PingsPerSecond <= 0 {
		return false
	}
	if r.Workload.OutageSignals > 0 && !r.verifiedOutage() {
		return false
	}
	if r.Workload.OutageSignals == 0 && r.Outage != nil {
		return false
	}
	return math.Abs(r.PingsPerSecond-float64(r.Successful)/r.ElapsedSeconds) <= 0.001
}

// Compare prints measured values and relative changes for comparable successful runs.
func Compare(output io.Writer, baseline, candidate Report) error {
	if baseline.Workload != candidate.Workload {
		return errors.New("benchmark workloads differ (signal count, outage count, concurrency, duration, warmup, pool, PostgreSQL image or platform)")
	}
	_, _ = fmt.Fprintf(output, "Baseline: %s | Candidate: %s\n", baseline.Revision, candidate.Revision)
	_, _ = fmt.Fprintf(output, "%-58s %14s %14s %12s\n", "Metric", "Baseline", "Candidate", "Change")
	compareValue(output, "Pings/sec", baseline.PingsPerSecond, candidate.PingsPerSecond)
	for _, key := range []string{"p50", "p95", "p99"} {
		compareOptional(output, "Latency "+key+" (ms)", key, baseline.LatencyMillis, candidate.LatencyMillis)
	}
	if baseline.Storage != nil && candidate.Storage != nil {
		compareValue(output, "Database bytes/ping", float64(baseline.Storage.DatabaseBytes)/float64(baseline.Successful), float64(candidate.Storage.DatabaseBytes)/float64(candidate.Successful))
		compareValue(output, "WAL bytes/ping", float64(baseline.Storage.WALBytes)/float64(baseline.Successful), float64(candidate.Storage.WALBytes)/float64(candidate.Successful))
	}
	if baseline.Outage != nil && candidate.Outage != nil {
		compareValue(output, "Outage admission (s)", baseline.Outage.AdmissionSeconds, candidate.Outage.AdmissionSeconds)
		compareValue(output, "Outage completion observed (s)", baseline.Outage.CompletionSeconds, candidate.Outage.CompletionSeconds)
		compareValue(output, "Peak sampled outstanding outage lag (s)", baseline.Outage.PeakLagSeconds, candidate.Outage.PeakLagSeconds)
	}
	compareDerived(output, baseline, candidate)
	compareResources(output, baseline, candidate)
	compareCounters(output, baseline, candidate)
	comparePostgres(output, baseline, candidate)
	return nil
}

// compareResources compares observed CPU and memory when both reports contain resource samples.
func compareResources(output io.Writer, baseline, candidate Report) {
	for _, role := range []string{"echo", "postgres"} {
		first, ok := baseline.Resources[role]
		last, exists := candidate.Resources[role]
		if !ok || !exists {
			continue
		}
		compareValue(output, role+" mean sampled CPU (%)", first.MeanCPUPercent, last.MeanCPUPercent)
		compareValue(output, role+" peak sampled CPU (%)", first.PeakCPUPercent, last.PeakCPUPercent)
		compareValue(output, role+" peak sampled memory (MiB)", float64(first.PeakMemoryBytes)/1048576, float64(last.PeakMemoryBytes)/1048576)
	}
}

// compareCounters compares shared counters as rates rather than totals affected by drain times.
func compareCounters(output io.Writer, baseline, candidate Report) {
	keys := make([]string, 0, len(baseline.Counters))
	for key := range baseline.Counters {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		if value, ok := candidate.Counters[key]; ok {
			compareValue(output, key+" /s", baseline.Counters[key]/baseline.ElapsedSeconds, value/candidate.ElapsedSeconds)
		}
	}
}

// compareDerived prints average latency and contention ratios calculated from matching counters.
func compareDerived(output io.Writer, baseline, candidate Report) {
	ratios := []struct {
		// label identifies the derived metric in the comparison.
		label string
		// numerator and denominator identify the source counter series.
		numerator, denominator string
		// scale converts the ratio to milliseconds or percent.
		scale float64
	}{
		{"Mean scheduler cycle (ms)", "echo_scheduler_cycle_duration_seconds_sum", "echo_scheduler_cycle_duration_seconds_count", 1000},
		{"Mean scheduler deadline lookup (ms)", "echo_scheduler_deadline_query_duration_seconds_sum", "echo_scheduler_deadline_query_duration_seconds_count", 1000},
		{"Mean pool acquisition (ms)", "echo_db_pool_acquire_duration_seconds_total", "echo_db_pool_acquires_total", 1000},
		{"Successful acquires encountering empty pool (%)", "echo_db_pool_empty_acquires_total", "echo_db_pool_acquires_total", 100},
	}
	for _, ratio := range ratios {
		first, ok := counterRatio(baseline.Counters, ratio.numerator, ratio.denominator)
		last, exists := counterRatio(candidate.Counters, ratio.numerator, ratio.denominator)
		if ok && exists {
			compareValue(output, ratio.label, first*ratio.scale, last*ratio.scale)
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
