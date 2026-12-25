package report

import (
	"fmt"
	"time"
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
	renderConsole(output, r.summarySections())
}

// summarySections prepares the verified measurements for rendering.
func (r Report) summarySections() []consoleSection {
	var output consoleSections
	output.section("Verified benchmark results")

	if r.Topology != "" && r.ProcessCount > 0 {
		output.row("Deployment", fmt.Sprintf("%s (%d processes, %d ingestion)", r.Topology, r.ProcessCount, len(r.ReplicaAcknowledgements)))
	}

	output.row("Signals / clients", fmt.Sprintf("%d / %d", r.Workload.Signals, r.Workload.Concurrency))
	output.row("Elapsed (with drain)", fmt.Sprintf("%.3fs", r.ElapsedSeconds))
	output.row("Throughput", fmt.Sprintf("%.1f pings/sec", r.PingsPerSecond))

	if count := len(r.ReplicaAcknowledgements); count > 0 {
		output.row("Mean per ingestor", fmt.Sprintf("%.1f pings/sec", r.PingsPerSecond/float64(count)))
	}

	if rate, ok := r.FinalFiveMinutes(); ok {
		output.row("Final five minutes", fmt.Sprintf("%.1f pings/sec", rate))
	}

	output.row("Committed pings", fmt.Sprintf("%d", r.Committed))

	r.historyRows(&output)

	output.row("Failed requests", fmt.Sprintf("%d", r.Failed))
	output.row("Latency p50/p95/p99", fmt.Sprintf("%.0f / %.0f / %.0f ms", r.LatencyMillis["p50"], r.LatencyMillis["p95"], r.LatencyMillis["p99"]))

	for _, role := range []string{"echo", "postgres"} {
		if usage, ok := r.Resources[role]; ok {
			output.row(role+" mean CPU / peak RAM", fmt.Sprintf("%.1f%% / %.1f MiB", usage.MeanCPUPercent, float64(usage.PeakMemoryBytes)/(1024*1024)))
		}
	}

	if r.Client != nil && r.Client.CPUSeconds != nil && r.Client.PeakRSSBytes != nil && r.ElapsedSeconds > 0 {
		output.row("Load CPU / peak RSS", fmt.Sprintf("%.1f%% / %.1f MiB", 100*(*r.Client.CPUSeconds)/r.ElapsedSeconds, float64(*r.Client.PeakRSSBytes)/(1024*1024)))
	}

	if r.Outage != nil {
		output.row("Overdue signals", fmt.Sprintf("%d in %.3fs", r.Outage.Signals, r.Outage.CompletionSeconds))
	}

	r.ingestionRows(&output)
	r.databaseRows(&output)

	if r.Extended != nil && r.Extended.StatementWAL != nil && r.Committed > 0 {
		output.row("SQL WAL per ping", fmt.Sprintf("%.1f B", r.Extended.StatementWAL.TotalBytes/float64(r.Committed)))
	}

	return output
}

// historyRows reports retained and removed pings during the measured window.
func (r Report) historyRows(output *consoleSections) {
	if h := r.PingHistory; h != nil && r.Workload.PingHistoryLimit > 0 {
		output.row("Retained / pruned in run", fmt.Sprintf("%d / %d", h.After.Retained, h.After.Pruned-h.Before.Pruned))
		if h.After.Overwritten > 0 {
			output.row("Overwritten in run", fmt.Sprintf("%d", h.After.Overwritten-h.Before.Overwritten))
		}

		if h.After.Excess != nil {
			output.row("Pings above signal limits", fmt.Sprintf("%d", *h.After.Excess))
		}
	}
}
