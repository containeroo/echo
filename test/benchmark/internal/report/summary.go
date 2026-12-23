package report

import (
	"time"

	"github.com/containeroo/echo/test/benchmark/internal/metrics"
)

// FinalFiveMinutes averages the last 300 full seconds of admission and excludes drain.
func (r Report) FinalFiveMinutes() (float64, bool) {
	const window = 300
	end := int(r.Workload.Duration / time.Second)
	if end < window || end > len(r.SuccessfulPerSecond) {
		return 0, false
	}
	var completed int64
	for _, count := range r.SuccessfulPerSecond[end-window : end] {
		completed += count
	}
	return float64(completed) / window, true
}

// PrintSummary renders the essential results of a verified benchmark.
func (r Report) PrintSummary(output *Writer) {
	output.Println("\nVerified benchmark results")
	if r.Topology != "" && r.ProcessCount > 0 {
		output.Printf("  %-26s %s (%d processes, %d ingestion)\n", "Deployment", r.Topology, r.ProcessCount, len(r.ReplicaAcknowledgements))
	}
	output.Printf("  %-26s %d / %d\n", "Signals / clients", r.Workload.Signals, r.Workload.Concurrency)
	output.Printf("  %-26s %.3fs\n", "Elapsed (with drain)", r.ElapsedSeconds)
	output.Printf("  %-26s %.1f pings/sec\n", "Throughput", r.PingsPerSecond)
	if rate, ok := r.FinalFiveMinutes(); ok {
		output.Printf("  %-26s %.1f pings/sec\n", "Final five minutes", rate)
	}
	if r.Postgres != nil {
		if hot, ok := metrics.HOTUpdates.Value(r.Postgres.Tables["public.signal_pings"].Counters); ok {
			output.Printf("  %-26s %.1f%%\n", "Ping history HOT updates", hot)
		}
	}
	output.Printf("  %-26s %d\n", "Committed pings", r.Committed)
	r.printHistorySummary(output)
	output.Printf("  %-26s %d\n", "Failed requests", r.Failed)
	output.Printf("  %-26s %.0f / %.0f / %.0f ms\n", "Latency p50/p95/p99", r.LatencyMillis["p50"], r.LatencyMillis["p95"], r.LatencyMillis["p99"])
	for _, role := range []string{"echo", "postgres"} {
		if usage, ok := r.Resources[role]; ok {
			output.Printf("  %-26s %.1f%% / %.1f MiB\n", role+" mean CPU / peak RAM", usage.MeanCPUPercent, float64(usage.PeakMemoryBytes)/(1024*1024))
		}
	}
	if r.Outage != nil {
		output.Printf("  %-26s %d in %.3fs\n", "Overdue signals", r.Outage.Signals, r.Outage.CompletionSeconds)
	}
	r.printStatementWAL(output, 5)
}

// printHistorySummary reports retained and removed pings during the measured window.
func (r Report) printHistorySummary(output *Writer) {
	if h := r.PingHistory; h != nil && r.Workload.PingHistoryLimit > 0 {
		output.Printf("  %-26s %d / %d\n", "Retained / pruned in run", h.After.Retained, h.After.Pruned-h.Before.Pruned)
		if h.After.Overwritten > 0 {
			output.Printf("  %-26s %d\n", "Overwritten in run", h.After.Overwritten-h.Before.Overwritten)
		}
		if h.After.Excess != nil {
			output.Printf("  %-26s %d\n", "Pings above signal limits", *h.After.Excess)
		}
	}
}
