package benchmark

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCounterDeltas(t *testing.T) {
	t.Parallel()
	key := "echo_db_pool_acquires_total"
	t.Run("counter difference", func(t *testing.T) {
		t.Parallel()
		got, err := counterDeltas(map[string]float64{key: 5}, map[string]float64{key: 12})
		if err != nil || got[key] != 7 {
			t.Fatalf("got %v, %v", got, err)
		}
	})
	t.Run("counter reset", func(t *testing.T) {
		t.Parallel()
		if _, err := counterDeltas(map[string]float64{key: 5}, map[string]float64{key: 1}); err == nil {
			t.Fatal("expected reset error")
		}
	})
	t.Run("missing series", func(t *testing.T) {
		t.Parallel()
		if _, err := counterDeltas(map[string]float64{key: 5}, nil); err == nil {
			t.Fatal("expected missing series error")
		}
	})
}

func TestMergeDockerStats(t *testing.T) {
	t.Parallel()
	config := Config{EchoContainer: "echo-fixture", PostgresContainer: "db-fixture"}
	samples := make(map[string]ResourceUsage)
	first := []byte(`{"Name":"echo-fixture","CPUPerc":"120.5%","MemUsage":"10MiB / 2GiB"}
{"Name":"db-fixture","CPUPerc":"300%","MemUsage":"1GiB / 2GiB"}`)
	second := []byte(`{"Name":"echo-fixture","CPUPerc":"79.5%","MemUsage":"12MiB / 2GiB"}
{"Name":"db-fixture","CPUPerc":"100%","MemUsage":"512MiB / 2GiB"}`)
	if err := mergeDockerStats(samples, first, config); err != nil {
		t.Fatal(err)
	}
	if err := mergeDockerStats(samples, second, config); err != nil {
		t.Fatal(err)
	}
	if got := samples["echo"]; got.Samples != 2 || got.MeanCPUPercent != 100 || got.PeakCPUPercent != 120.5 || got.PeakMemoryBytes != 12*1048576 {
		t.Fatalf("unexpected Echo sample: %+v", got)
	}
	if got := samples["postgres"]; got.MeanCPUPercent != 200 || got.PeakMemoryBytes != 1073741824 {
		t.Fatalf("unexpected PostgreSQL sample: %+v", got)
	}
	if err := mergeDockerStats(samples, []byte(`{"Name":"echo-fixture","CPUPerc":"0%","MemUsage":"1MiB / 2GiB"}`), config); err == nil {
		t.Fatal("expected incomplete observation error")
	}
}

func TestReportComparison(t *testing.T) {
	t.Parallel()
	config := Config{Concurrency: 32, Duration: time.Second, Warmup: time.Second, DatabaseConnections: 32, PostgresImage: "postgres:19"}
	first := result{success: 100, elapsed: time.Second}
	first.histogram[7] = 100
	baseline := newReport(config, 1000, &first, 100, map[string]float64{"echo_db_pool_acquires_total": 100})
	second := result{success: 200, elapsed: time.Second}
	second.histogram[4] = 200
	candidate := newReport(config, 1000, &second, 200, map[string]float64{"echo_db_pool_acquires_total": 200})
	path := filepath.Join(t.TempDir(), "baseline.json")
	if err := writeReport(path, baseline); err != nil {
		t.Fatal(err)
	}
	read, err := ReadReport(path)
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
	if err := Compare(&output, read, candidate); err == nil {
		t.Fatal("expected workload mismatch")
	}
	baseline.Committed--
	if err := writeReport(path, baseline); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadReport(path); err == nil {
		t.Fatal("expected unverified report error")
	}
}
