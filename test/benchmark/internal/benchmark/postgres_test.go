package benchmark

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// postgresFixture decodes a representative PostgreSQL snapshot including optional PostgreSQL 19 counters.
func postgresFixture(t *testing.T) *postgresSnapshot {
	t.Helper()
	snapshot, err := decodePostgresSnapshot([]byte(`{
  "settings":{"server_version":"19.0","fsync":"on","full_page_writes":"on","synchronous_commit":"on","track_counts":"on","wal_compression":"off"},
  "resets":{"wal":null,"checkpointer":"2026-12-11T00:00:00+00:00","database":null},
  "counters":{"wal_records":100,"wal_fpi":10,"wal_bytes":10000,"wal_fpi_bytes":8000,"checkpoints_timed":1,"checkpoints_requested":2,"checkpoint_write_ms":100.5,"checkpoint_sync_ms":2.5},
  "tables":{"public.signals":{"counters":{"n_tup_upd":100,"n_tup_hot_upd":10,"autovacuum_count":1},"live_tuples":1000,"dead_tuples":200,"heap_bytes":100000,"table_bytes":110000,"index_bytes":50000,"total_bytes":160000,"indexes":{"signals_pkey":50000}}}
}`))
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func TestPostgresDifference(t *testing.T) {
	t.Parallel()
	t.Run("activity and estimated sizes", func(t *testing.T) {
		t.Parallel()
		before, after := postgresFixture(t), postgresFixture(t)
		after.Counters["wal_bytes"] += 2000
		after.Counters["wal_fpi_bytes"] += 1500
		table := after.Tables["public.signals"]
		table.Counters["n_tup_upd"] += 100
		table.Counters["n_tup_hot_upd"] += 25
		table.DeadTuples = 10 // Vacuum may decrease an estimate.
		table.IndexBytes += 8192
		after.Tables["public.signals"] = table
		report, err := postgresDifference(before, after)
		if err != nil {
			t.Fatal(err)
		}
		got := report.Tables["public.signals"]
		if report.Counters["wal_bytes"] != 2000 || report.Counters["wal_fpi_bytes"] != 1500 || got.Counters["n_tup_hot_upd"] != 25 || got.Counters["n_tup_upd"] != 100 || got.After.DeadTuples != 10 || got.Before.DeadTuples != 200 || got.After.IndexBytes-got.Before.IndexBytes != 8192 {
			t.Fatalf("unexpected diagnostics: %+v", report)
		}
		var output bytes.Buffer
		report.print(&output)
		if !strings.Contains(output.String(), "HOT updates (%): 25.000") || !strings.Contains(output.String(), "WAL full-page image bytes (%): 75.000") {
			t.Fatal(output.String())
		}
	})
	t.Run("optional counter absent", func(t *testing.T) {
		t.Parallel()
		before, after := postgresFixture(t), postgresFixture(t)
		delete(before.Counters, "wal_fpi_bytes")
		delete(after.Counters, "wal_fpi_bytes")
		report, err := postgresDifference(before, after)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := report.Counters["wal_fpi_bytes"]; ok {
			t.Fatal("unavailable statistic reported as zero")
		}
	})
	t.Run("counter reset", func(t *testing.T) {
		t.Parallel()
		before, after := postgresFixture(t), postgresFixture(t)
		after.Counters["wal_records"] = 0
		if _, err := postgresDifference(before, after); err == nil {
			t.Fatal("expected reset error")
		}
	})
	t.Run("reset timestamp changes", func(t *testing.T) {
		t.Parallel()
		before, after := postgresFixture(t), postgresFixture(t)
		after.Resets["wal"] = "changed"
		if _, err := postgresDifference(before, after); err == nil {
			t.Fatal("expected reset error")
		}
	})
	t.Run("settings change within run", func(t *testing.T) {
		t.Parallel()
		before, after := postgresFixture(t), postgresFixture(t)
		after.Settings["wal_compression"] = "lz4"
		if _, err := postgresDifference(before, after); err == nil {
			t.Fatal("expected configuration change error")
		}
	})
}

func TestPostgresReportComparison(t *testing.T) {
	t.Parallel()
	before, after := postgresFixture(t), postgresFixture(t)
	after.Counters["wal_bytes"] += 2000
	after.Counters["wal_fpi_bytes"] += 1500
	diagnostics, err := postgresDifference(before, after)
	if err != nil {
		t.Fatal(err)
	}
	config := Config{Concurrency: 32, Duration: time.Second}
	measured := result{success: 100, elapsed: time.Second}
	baseline := newReport(config, 1000, &measured, 100, nil)
	baseline.Postgres = diagnostics
	path := filepath.Join(t.TempDir(), "baseline.json")
	if err := writeReport(path, baseline); err != nil {
		t.Fatal(err)
	}
	candidate, err := ReadReport(path)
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
	if err := Compare(&output, baseline, candidate); err != nil || !strings.Contains(output.String(), "statistics comparison unavailable") {
		t.Fatalf("old report compatibility: %s, %v", output.String(), err)
	}
}
