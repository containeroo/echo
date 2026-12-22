package report

// PrintSummary renders the essential results of a verified benchmark.
func (r Report) PrintSummary(output *Writer) {
	output.Println("\nVerified benchmark results")
	if r.Topology != "" && r.ProcessCount > 0 {
		output.Printf("  %-26s %s (%d processes, %d ingestion)\n", "Deployment", r.Topology, r.ProcessCount, len(r.ReplicaAcknowledgements))
	}
	output.Printf("  %-26s %d / %d\n", "Signals / clients", r.Workload.Signals, r.Workload.Concurrency)
	output.Printf("  %-26s %.3fs\n", "Elapsed (with drain)", r.ElapsedSeconds)
	output.Printf("  %-26s %.1f pings/sec\n", "Throughput", r.PingsPerSecond)
	output.Printf("  %-26s %d\n", "Committed pings", r.Committed)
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
