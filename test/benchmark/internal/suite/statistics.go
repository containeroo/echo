package suite

import (
	"slices"

	"github.com/containeroo/echo/test/benchmark/internal/metrics"
	"github.com/containeroo/echo/test/benchmark/internal/report"
)

// throughput summarizes all verified measurements of one ingestion profile.
type throughput struct {
	minimum   float64 // Lowest committed rate.
	median    float64 // Median committed rate.
	maximum   float64 // Highest committed rate.
	committed int64   // Total durable pings across repeats.
}

// summarizeThroughput computes the distribution for a nonempty group of verified reports.
func summarizeThroughput(rows []report.Report) throughput {
	rates := make([]float64, 0, len(rows))
	var committed int64
	for _, r := range rows {
		rates = append(rates, r.PingsPerSecond)
		committed += r.Committed
	}

	slices.Sort(rates)
	return throughput{
		minimum:   rates[0],
		median:    median(rates),
		maximum:   rates[len(rates)-1],
		committed: committed,
	}
}

// median takes sorted values and returns the middle measurement or the midpoint of the central pair.
func median(values []float64) float64 {
	n := len(values)
	return (values[(n-1)/2] + values[n/2]) / 2
}

// statistic requires observations for every repeat before reporting a median.
func statistic(rows []report.Report, get func(report.Report) (float64, bool)) (float64, bool) {
	values := make([]float64, 0, len(rows))
	for _, r := range rows {
		v, ok := get(r)
		if !ok {
			return 0, false
		}
		values = append(values, v)
	}

	slices.Sort(values)
	return median(values), true
}

// latency reports the median of per-run percentiles in milliseconds.
func latency(rows []report.Report, key string) (float64, bool) {
	return statistic(rows, func(r report.Report) (float64, bool) {
		v, ok := r.LatencyMillis[key]
		return v, ok
	})
}

// cpu summarizes mean CPU percentages across runs.
func cpu(rows []report.Report, role string) (float64, bool) {
	return statistic(rows, func(r report.Report) (float64, bool) {
		v, ok := r.Resources[role]
		return v.MeanCPUPercent, ok
	})
}

// peak summarizes per-run peak memory in MiB.
func peak(rows []report.Report, role string) (float64, bool) {
	return statistic(rows, func(r report.Report) (float64, bool) {
		v, ok := r.Resources[role]
		return float64(v.PeakMemoryBytes) / (1024 * 1024), ok
	})
}

// batchSize summarizes the observed number of requests per batch.
func batchSize(rows []report.Report) (float64, bool) {
	return statistic(rows, func(r report.Report) (float64, bool) {
		return metrics.Ratio(r.Counters, "echo_ingestion_batch_size_sum", "echo_ingestion_batch_size_count")
	})
}

// fallback reports individually processed requests as a percentage of successes.
func fallback(rows []report.Report) (float64, bool) {
	return statistic(rows, func(r report.Report) (float64, bool) {
		v, ok := r.Counters["echo_ingestion_fallback_pings_total"]
		return 100 * v / float64(r.Successful), ok
	})
}
