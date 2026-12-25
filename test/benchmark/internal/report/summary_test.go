package report

import (
	"strings"
	"testing"
	"time"
)

func TestPrintSummary(t *testing.T) {
	t.Parallel()

	t.Run("verified throughput and resources", func(t *testing.T) {
		t.Parallel()
		result := Report{
			Topology:                "split",
			ProcessCount:            6,
			ReplicaAcknowledgements: []int64{1364085, 1364085, 1364085, 1364085},
			Workload: Workload{
				Signals:     100000,
				Concurrency: 1024,
			},
			ElapsedSeconds: 60,
			Successful:     5456340,
			Committed:      5456340,
			PingsPerSecond: 90939,
			LatencyMillis:  map[string]float64{"p50": 11, "p95": 19, "p99": 28},
			Resources: map[string]ResourceUsage{
				"echo": {MeanCPUPercent: 400, PeakMemoryBytes: 128 * 1024 * 1024},
			},
		}
		var buffer strings.Builder
		output := NewWriter(&buffer)
		result.PrintSummary(output)

		if err := output.Err(); err != nil {
			t.Fatal(err)
		}

		for _, expected := range []string{
			"Verified benchmark results",
			"split (6 processes, 4 ingestion)",
			"90939.0 pings/sec",
			"5456340",
			"11 / 19 / 28 ms",
			"400.0% / 128.0 MiB",
		} {
			if !strings.Contains(buffer.String(), expected) {
				t.Errorf("summary missing %q: %s", expected, buffer.String())
			}
		}

		if strings.Contains(buffer.String(), "PostgreSQL statistics") || strings.Contains(buffer.String(), "postgres CPU") {
			t.Fatal("summary includes detailed or unavailable diagnostics")
		}
	})
}

// TestPrintIngestionSummary verifies measured batch utilization and queue wait.
func TestPrintIngestionSummary(t *testing.T) {
	t.Parallel()
	r := Report{ElapsedSeconds: 2, Ingestion: &IngestionSettings{Size: 256}, Counters: map[string]float64{
		"echo_ingestion_batch_size_sum":           400,
		"echo_ingestion_batch_size_count":         2,
		"echo_ingestion_queue_wait_seconds_sum":   0.4,
		"echo_ingestion_queue_wait_seconds_count": 400,
	}}

	var buffer strings.Builder
	r.printIngestionSummary(NewWriter(&buffer))

	for _, expected := range []string{"200.00", "78.1%", "1.000 ms"} {
		if !strings.Contains(buffer.String(), expected) {
			t.Errorf("missing %q: %s", expected, buffer.String())
		}
	}
}

func TestFinalFiveMinutes(t *testing.T) {
	t.Parallel()
	r := Report{
		Workload:            Workload{Duration: 15 * time.Minute},
		SuccessfulPerSecond: make([]int64, 901),
	}
	r.SuccessfulPerSecond[599] = 999
	r.SuccessfulPerSecond[600] = 300
	r.SuccessfulPerSecond[899] = 600
	r.SuccessfulPerSecond[900] = 999
	if rate, ok := r.FinalFiveMinutes(); !ok || rate != 3 {
		t.Fatalf("final window including both boundaries: %v, %v", rate, ok)
	}
	r.SuccessfulPerSecond = nil
	if _, ok := r.FinalFiveMinutes(); ok {
		t.Fatal("missing timeline returned a rate")
	}
}
