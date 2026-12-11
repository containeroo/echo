package benchmark

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// reportSchemaVersion identifies the supported JSON report schema.
const reportSchemaVersion = 1

// Workload identifies settings that must match when comparing benchmark results.
type Workload struct {
	// Signals is the number of seeded signal targets.
	Signals int `json:"signals"`
	// OutageSignals counts additional non-pinging signals made overdue.
	OutageSignals int `json:"outage_signals,omitempty"`
	// Concurrency is the number of closed-loop workers.
	Concurrency int `json:"concurrency"`
	// Duration is the configured admission window.
	Duration time.Duration `json:"duration_ns"`
	// Warmup is the configured warmup window.
	Warmup time.Duration `json:"warmup_ns"`
	// DatabaseConnections is the configured database pool limit, or zero if unspecified.
	DatabaseConnections int `json:"database_connections"`
	// PostgresImage identifies the PostgreSQL image used by the fixture.
	PostgresImage string `json:"postgres_image"`
	// Platform identifies the load generator OS and architecture.
	Platform string `json:"platform"`
}

// Report stores a completed, verified benchmark and its diagnostics.
type Report struct {
	// SchemaVersion identifies the JSON contract.
	SchemaVersion int `json:"schema_version"`
	// Revision identifies the checked-out Echo source revision, if available.
	Revision string `json:"revision"`
	// Workload records comparable settings.
	Workload Workload `json:"workload"`
	// ElapsedSeconds includes the final request drain.
	ElapsedSeconds float64 `json:"elapsed_seconds"`
	// Successful is the number of acknowledged pings.
	Successful int64 `json:"successful"`
	// Failed is the number of unsuccessful requests.
	Failed int64 `json:"failed"`
	// Committed is the delta of the committed ping counter.
	Committed int64 `json:"committed"`
	// PingsPerSecond is successful throughput over elapsed time.
	PingsPerSecond float64 `json:"pings_per_second"`
	// LatencyMillis stores successful nearest-rank percentiles in millisecond buckets.
	LatencyMillis map[string]float64 `json:"latency_ms"`
	// Counters stores measured counter and histogram sum/count deltas.
	Counters map[string]float64 `json:"counter_deltas"`
	// Storage measures physical database allocation and WAL insertion growth.
	Storage *StorageGrowth `json:"storage,omitempty"`
	// Postgres contains measured PostgreSQL WAL, checkpoint and relation diagnostics.
	Postgres *PostgresDiagnostics `json:"postgres,omitempty"`
	// Outage records verified mass-outage processing when requested.
	Outage *OutageResult `json:"outage,omitempty"`
	// Resources holds sampled Docker resource usage by container role.
	Resources map[string]ResourceUsage `json:"resources,omitempty"`
}

// newReport constructs a result only after successful acknowledgements and commits have been verified.
func newReport(config Config, signals int, measured *result, committed int64, counters map[string]float64) Report {
	return Report{
		SchemaVersion: reportSchemaVersion,
		Revision:      config.Revision,
		Workload: Workload{
			Signals: signals, OutageSignals: config.OutageSignals, Concurrency: config.Concurrency, Duration: config.Duration, Warmup: config.Warmup,
			DatabaseConnections: config.DatabaseConnections, PostgresImage: config.PostgresImage, Platform: runtime.GOOS + "/" + runtime.GOARCH,
		},
		ElapsedSeconds: measured.elapsed.Seconds(), Successful: measured.success, Failed: measured.failed(), Committed: committed,
		PingsPerSecond: float64(measured.success) / measured.elapsed.Seconds(),
		LatencyMillis:  map[string]float64{"p50": measured.percentileMillis(50), "p95": measured.percentileMillis(95), "p99": measured.percentileMillis(99)},
		Counters:       counters,
	}
}

// printDiagnostics summarizes optional metrics and resource observations without treating missing data as zero.
func (r Report) printDiagnostics(output io.Writer) {
	if r.Outage != nil {
		fmt.Fprintf(output, "Outage: %d signals committed missing | admission %.3fs | completion observed %.3fs after admission started | max sampled outstanding lag %.3fs\n", r.Outage.Signals, r.Outage.AdmissionSeconds, r.Outage.CompletionSeconds, r.Outage.PeakLagSeconds)
	}
	_, _ = fmt.Fprintln(output, "\nMeasured-window diagnostics (scrape and drain boundaries included):")
	for _, key := range diagnosticCounters {
		if value, ok := r.Counters[key]; ok {
			fmt.Fprintf(output, "  %s: %.6g\n", key, value)
		}
	}
	printAverage(output, r.Counters, "Mean pool acquisition (ms)", "echo_db_pool_acquire_duration_seconds_total", "echo_db_pool_acquires_total", 1000)
	printAverage(output, r.Counters, "Acquires encountering empty pool (%)", "echo_db_pool_empty_acquires_total", "echo_db_pool_acquires_total", 100)
	printAverage(output, r.Counters, "Mean scheduler cycle (ms)", "echo_scheduler_cycle_duration_seconds_sum", "echo_scheduler_cycle_duration_seconds_count", 1000)
	printAverage(output, r.Counters, "Mean scheduler deadline lookup (ms)", "echo_scheduler_deadline_query_duration_seconds_sum", "echo_scheduler_deadline_query_duration_seconds_count", 1000)
	if r.Storage != nil {
		fmt.Fprintf(output, "Database growth: %d bytes (%.1f B/ping)\n", r.Storage.DatabaseBytes, float64(r.Storage.DatabaseBytes)/float64(r.Successful))
		fmt.Fprintf(output, "WAL generated:   %d bytes (%.1f B/ping)\n", r.Storage.WALBytes, float64(r.Storage.WALBytes)/float64(r.Successful))
	}
	if r.Postgres != nil {
		r.Postgres.print(output)
	}
	for _, role := range []string{"echo", "postgres"} {
		if sample, ok := r.Resources[role]; ok {
			fmt.Fprintf(output, "%s: mean sampled CPU %.1f%%, peak sampled CPU %.1f%%, peak sampled memory %.1f MiB (%d samples)\n", role, sample.MeanCPUPercent, sample.PeakCPUPercent, float64(sample.PeakMemoryBytes)/(1024*1024), sample.Samples)
			continue
		}
		if r.Storage != nil {
			fmt.Fprintf(output, "%s: no completed resource samples\n", role)
		}
	}
}

// printAverage formats a ratio only when both counters are available.
func printAverage(output io.Writer, counters map[string]float64, label, numerator, denominator string, scale float64) {
	if ratio, ok := counterRatio(counters, numerator, denominator); ok {
		fmt.Fprintf(output, "%s: %.3f\n", label, ratio*scale)
	}
}

// writeReport replaces the requested JSON file atomically after a successful benchmark.
func writeReport(path string, report Report) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".echo-benchmark-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name()) // nolint:errcheck
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(report); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
