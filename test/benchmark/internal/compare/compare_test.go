package compare

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReportComparison(t *testing.T) {
	t.Parallel()
	baseline := verifiedFixture(100)
	baseline.LatencyMillis = map[string]float64{"p50": 7, "p95": 7, "p99": 7}
	baseline.Counters = map[string]float64{"echo_db_pool_acquires_total": 100}
	candidate := verifiedFixture(200)
	candidate.LatencyMillis = map[string]float64{"p50": 4, "p95": 4, "p99": 4}
	candidate.Counters = map[string]float64{"echo_db_pool_acquires_total": 200}
	path := filepath.Join(t.TempDir(), "baseline.json")

	if err := benchreport.Write(path, baseline); err != nil {
		t.Fatal(err)
	}

	read, err := benchreport.Read(path)
	if err != nil {
		t.Fatal(err)
	}

	var output bytes.Buffer

	if err := Compare(&output, read, candidate); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(output.String(), "+100.0%") || !strings.Contains(output.String(), "-42.9%") {
		t.Fatal(output.String())
	}
	candidate.Workload.Concurrency++
	candidate.Workload.Platform = "linux/arm64"
	candidate.Workload.ClientLocation = "docker"
	output.Reset()

	if err := Compare(&output, read, candidate); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(output.String(), "Concurrency differs") || !strings.Contains(output.String(), "Load client location or platform differs") {
		t.Fatal(output.String())
	}
	baseline.Committed--
	require.Error(t, benchreport.Write(path, baseline))
	data, err := json.Marshal(baseline)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o600))

	if _, err := benchreport.Read(path); err == nil {
		t.Fatal("expected unverified report error")
	}
}

func TestOutageReport(t *testing.T) {
	t.Parallel()
	baseline := verifiedFixture(100)
	baseline.Workload.OutageSignals = 100
	baseline.Counters = map[string]float64{"echo_scheduler_processed_signals_total": 100}
	baseline.Outage = &benchreport.OutageResult{
		Signals:           100,
		AdmissionSeconds:  1,
		CompletionSeconds: 5,
		PeakLagSeconds:    4,
	}
	candidate := baseline
	candidate.SchedulerBatchSize = 256
	candidate.Outage = &benchreport.OutageResult{
		Signals:           100,
		AdmissionSeconds:  1,
		CompletionSeconds: 3,
		PeakLagSeconds:    2,
	}
	path := filepath.Join(t.TempDir(), "outage.json")

	if err := benchreport.Write(path, baseline); err != nil {
		t.Fatal(err)
	}

	read, err := benchreport.Read(path)
	if err != nil {
		t.Fatal(err)
	}

	var output bytes.Buffer

	if err := Compare(&output, read, candidate); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(output.String(), "Scheduler batch size: 0 vs 256") {
		t.Fatal(output.String())
	}
	if !strings.Contains(output.String(), "Outage completion observed (s)") || !strings.Contains(output.String(), "-40.0%") {
		t.Fatal(output.String())
	}
	if !strings.Contains(output.String(), "Outage processing observed (s)") || !strings.Contains(output.String(), "-50.0%") {
		t.Fatal(output.String())
	}
	candidate.Workload.OutageSignals++

	if err := Compare(&output, read, candidate); err == nil {
		t.Fatal("expected workload mismatch")
	}

	baseline.Outage.Signals--
	require.Error(t, benchreport.Write(path, baseline))
	data, err := json.Marshal(baseline)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o600))

	if _, err := benchreport.Read(path); err == nil {
		t.Fatal("expected unverified outage report error")
	}
}

func TestTopologyBudgetComparison(t *testing.T) {
	t.Parallel()
	baseline := verifiedFixture(100)
	baseline.Topology, baseline.ProcessCount = "combined", 3
	baseline.CPUsPerProcess, baseline.MemoryPerProcess = "1", "512m"
	candidate := baseline
	candidate.Topology = "split"
	var output bytes.Buffer

	if err := Compare(&output, baseline, candidate); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(output.String(), "Layouts: combined") || strings.Contains(output.String(), "Resource budgets differ") {
		t.Fatal(output.String())
	}
	output.Reset()
	candidate.CPUsPerProcess = "2"

	if err := Compare(&output, baseline, candidate); err != nil || !strings.Contains(output.String(), "Resource budgets differ") {
		t.Fatalf("expected resource warning: %s, %v", output.String(), err)
	}
}

func TestConnectionBudgetComparison(t *testing.T) {
	t.Parallel()

	t.Run("different budgets are comparable with a warning", func(t *testing.T) {
		t.Parallel()
		baseline := verifiedFixture(100)
		baseline.Workload.DatabaseConnections = 8
		candidate := verifiedFixture(200)
		candidate.Workload.DatabaseConnections = 24

		var output bytes.Buffer

		if err := Compare(&output, baseline, candidate); err != nil {
			t.Fatal(err)
		}

		if !strings.Contains(output.String(), "Database connection budgets: 8 vs 24") ||
			!strings.Contains(output.String(), "Database connection budgets differ") ||
			!strings.Contains(output.String(), "+100.0%") {
			t.Fatal(output.String())
		}
		if baseline.Workload.DatabaseConnections != 8 || candidate.Workload.DatabaseConnections != 24 {
			t.Fatal("comparison modified the original budgets")
		}
	})

	t.Run("equal known budgets need no warning", func(t *testing.T) {
		t.Parallel()
		baseline := verifiedFixture(100)
		baseline.Workload.DatabaseConnections = 24
		candidate := baseline

		var output bytes.Buffer

		if err := Compare(&output, baseline, candidate); err != nil {
			t.Fatal(err)
		}

		if !strings.Contains(output.String(), "Database connection budgets: 24 vs 24") ||
			strings.Contains(output.String(), "Database connection budgets differ") {
			t.Fatal(output.String())
		}
	})

	t.Run("unspecified budgets warn", func(t *testing.T) {
		t.Parallel()
		baseline := verifiedFixture(100)
		candidate := baseline

		var output bytes.Buffer

		if err := Compare(&output, baseline, candidate); err != nil {
			t.Fatal(err)
		}

		if !strings.Contains(output.String(), "Database connection budgets differ or are unspecified") {
			t.Fatal(output.String())
		}
	})

	t.Run("different budgets do not hide workload mismatches", func(t *testing.T) {
		t.Parallel()
		baseline := verifiedFixture(100)
		baseline.Workload.DatabaseConnections = 8
		candidate := baseline
		candidate.Workload.DatabaseConnections = 24
		candidate.Workload.Signals++

		var output bytes.Buffer

		if err := Compare(&output, baseline, candidate); err == nil || !strings.Contains(err.Error(), "benchmark workloads differ") {
			t.Fatalf("expected workload mismatch, got %v", err)
		}

		if output.Len() != 0 {
			t.Fatal("incompatible reports must not produce comparison output")
		}
	})
}

func TestPostgresReportComparison(t *testing.T) {
	t.Parallel()
	baseline := verifiedFixture(100)
	baseline.Postgres = &benchreport.PostgresDiagnostics{
		Settings: map[string]string{"wal_compression": "off"},
		Counters: map[string]float64{"wal_bytes": 2000, "wal_fpi_bytes": 1500},
	}
	path := filepath.Join(t.TempDir(), "baseline.json")

	if err := benchreport.Write(path, baseline); err != nil {
		t.Fatal(err)
	}

	candidate, err := benchreport.Read(path)
	if err != nil {
		t.Fatal(err)
	}

	candidate.Postgres.Settings["wal_compression"] = "lz4"
	candidate.Postgres.Counters["wal_fpi_bytes"] = 500
	var output bytes.Buffer

	if err := Compare(&output, baseline, candidate); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(output.String(), "wal_compression: off -> lz4") || !strings.Contains(output.String(), "WAL full-page image bytes (%)") {
		t.Fatal(output.String())
	}
	baseline.Postgres = nil
	output.Reset()

	if err := Compare(
		&output,
		baseline,
		candidate,
	); err != nil || !strings.Contains(output.String(), "statistics comparison unavailable") {
		t.Fatalf("old report compatibility: %s, %v", output.String(), err)
	}
}

// verifiedFixture constructs an independent, verified report for comparator tests.
func verifiedFixture(successful int64) benchreport.Report {
	return benchreport.Report{
		SchemaVersion: benchreport.SchemaVersion,
		Workload: benchreport.Workload{
			Signals:     1000,
			Concurrency: 32,
			Duration:    time.Second,
		},
		Successful:     successful,
		Committed:      successful,
		ElapsedSeconds: 1,
		PingsPerSecond: float64(successful),
	}
}

func TestPlannerDiagnosticComparison(t *testing.T) {
	t.Parallel()
	baseline := verifiedFixture(100)
	candidate := baseline
	candidate.Workload.AnalyzeAfterWarmup = true
	candidate.Workload.ExplainSampleRate = 0.001
	var output bytes.Buffer

	if err := Compare(&output, baseline, candidate); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(output.String(), "Post-warmup ANALYZE settings differ") || !strings.Contains(output.String(), "Live plan sampling fractions") {
		t.Fatal(output.String())
	}
	candidate.Workload.HistoryPerSignal = 100

	if err := Compare(&output, baseline, candidate); err == nil {
		t.Fatal("expected different seeded populations to be rejected")
	}
}

func TestProfilingWarning(t *testing.T) {
	t.Run("warns about profiled baselines", func(t *testing.T) {
		t.Parallel()
		baseline, candidate := verifiedFixture(100), verifiedFixture(100)
		candidate.Profile = &benchreport.Profile{
			Mode:     "cpu",
			Duration: 20 * time.Second,
			Replica:  1,
			File:     "result.cpu.pprof",
			Bytes:    200,
		}
		var output bytes.Buffer
		require.NoError(t, Compare(&output, baseline, candidate))
		assert.Contains(t, output.String(), "do not use profiled runs as throughput baselines")
	})
}

func TestEventIndexComparison(t *testing.T) {
	t.Parallel()
	baseline, candidate := verifiedFixture(100), verifiedFixture(100)
	baseline.Workload.EventAgeIndex = "btree"
	candidate.Workload.EventAgeIndex = "brin"
	baseline.Workload.ExpiredHistoryPerSignal = 100
	candidate.Workload.ExpiredHistoryPerSignal = 100
	initial, remaining, complete := int64(1000), int64(200), int64(0)
	baseline.PingHistory = &benchreport.PingHistoryChange{
		Before: benchreport.PingHistoryCounts{Expired: &initial},
		After:  benchreport.PingHistoryCounts{Expired: &remaining},
	}
	candidate.PingHistory = &benchreport.PingHistoryChange{
		Before: benchreport.PingHistoryCounts{Expired: &initial},
		After:  benchreport.PingHistoryCounts{Expired: &complete},
	}
	baseline.Postgres = &benchreport.PostgresDiagnostics{Tables: map[string]benchreport.PostgresTableDiagnostics{
		"public.signal_events": {
			Before: benchreport.TableSnapshot{Indexes: map[string]int64{"signal_events_retention": 8192, "signal_events_signal_id_occurred_at_idx": 16384}},
			After: benchreport.TableSnapshot{Indexes: map[string]int64{
				"signal_events_retention":                 16384,
				"signal_events_signal_id_occurred_at_idx": 32768,
			}},
		},
	}}
	candidate.Postgres = &benchreport.PostgresDiagnostics{Tables: map[string]benchreport.PostgresTableDiagnostics{
		"public.signal_events": {
			Before: benchreport.TableSnapshot{Indexes: map[string]int64{
				"signal_events_retention_brin":            8192,
				"signal_events_signal_id_occurred_at_idx": 16384,
			}},
			After: benchreport.TableSnapshot{Indexes: map[string]int64{
				"signal_events_retention_brin":            8192,
				"signal_events_signal_id_occurred_at_idx": 16384,
			}},
		},
	}}
	var output bytes.Buffer

	if err := Compare(&output, baseline, candidate); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(output.String(), "Event age index layouts: btree vs brin") ||
		!strings.Contains(output.String(), "Event age index growth bytes/ping") ||
		!strings.Contains(output.String(), "Per-signal history index growth bytes/ping") ||
		!strings.Contains(output.String(), "Event heap growth bytes/ping") ||
		!strings.Contains(output.String(), "Expired pings remaining") {
		t.Fatal(output.String())
	}
	candidate.Workload.ExpiredHistoryPerSignal++

	if err := Compare(&output, baseline, candidate); err == nil {
		t.Fatal("expected mismatched expired populations to be rejected")
	}
}
