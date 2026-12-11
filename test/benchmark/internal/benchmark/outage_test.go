package benchmark

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOutageReport(t *testing.T) {
	t.Parallel()
	config := Config{OutageSignals: 100, Concurrency: 32, Duration: time.Minute}
	measured := result{success: 100, elapsed: time.Second}
	baseline := newReport(config, 1000, &measured, 100, map[string]float64{"echo_scheduler_processed_signals_total": 100})
	baseline.Outage = &OutageResult{Signals: 100, AdmissionSeconds: 1, CompletionSeconds: 5, PeakLagSeconds: 4}
	candidate := baseline
	candidate.Outage = &OutageResult{Signals: 100, AdmissionSeconds: 1, CompletionSeconds: 3, PeakLagSeconds: 2}
	path := filepath.Join(t.TempDir(), "outage.json")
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
	if !strings.Contains(output.String(), "Outage completion observed (s)") || !strings.Contains(output.String(), "-40.0%") {
		t.Fatal(output.String())
	}
	candidate.Workload.OutageSignals++
	if err := Compare(&output, read, candidate); err == nil {
		t.Fatal("expected workload mismatch")
	}
	baseline.Outage.Signals--
	if err := writeReport(path, baseline); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadReport(path); err == nil {
		t.Fatal("expected unverified outage report error")
	}
}

func TestOutageCancellation(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	observation := <-startOutage(ctx, Config{OutageSignals: 100, Duration: time.Minute}, io.Discard)
	if !errors.Is(observation.err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", observation.err)
	}
}

func TestOutageConfig(t *testing.T) {
	t.Parallel()
	config := Config{URL: "http://localhost", MetricsURL: "http://localhost/metrics", IDsFile: "ids", Concurrency: 32, Duration: time.Minute, OutageSignals: 100}
	if err := config.Validate(); err == nil {
		t.Fatal("expected missing Docker fixture error")
	}
	config.EchoContainer, config.PostgresContainer = "echo", "postgres"
	if err := config.Validate(); err != nil {
		t.Fatal(err)
	}
	config.Duration = outageStartDelay
	if err := config.Validate(); err == nil {
		t.Fatal("expected invalid duration error")
	}
}

func TestOutageProgress(t *testing.T) {
	t.Parallel()
	result := &OutageResult{}
	if err := result.recordProgress([]byte("25 1.5"), 100); err != nil {
		t.Fatal(err)
	}
	if err := result.recordProgress([]byte("100 0"), 100); err != nil {
		t.Fatal(err)
	}
	if result.Signals != 100 || result.PeakLagSeconds != 1.5 {
		t.Fatalf("unexpected progress: %+v", result)
	}
	if err := result.recordProgress([]byte("99 0"), 100); err == nil {
		t.Fatal("expected decreasing progress to fail")
	}
	if err := result.recordProgress([]byte("101 0"), 100); err == nil {
		t.Fatal("expected excessive progress to fail")
	}
}

func TestVerifyBatchCalls(t *testing.T) {
	t.Parallel()
	config := Config{OutageSignals: 203, ExpectedBatchSize: 100}
	counters := map[string]float64{"echo_scheduler_process_duration_seconds_count": 2}
	if err := verifyBatchCalls(config, counters); err == nil {
		t.Fatal("expected insufficient batch calls to fail")
	}
	counters["echo_scheduler_process_duration_seconds_count"] = 3
	if err := verifyBatchCalls(config, counters); err != nil {
		t.Fatal(err)
	}
	config.ExpectedBatchSize = 0
	if err := verifyBatchCalls(config, nil); err != nil {
		t.Fatal(err)
	}
}

func TestOutageProgressFailure(t *testing.T) {
	t.Parallel()
	result := &OutageResult{Signals: 25}
	err := drainOutage(context.Background(), 100, result, io.Discard, func(context.Context) ([]byte, error) {
		return nil, context.DeadlineExceeded
	})
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "25 of 100") {
		t.Fatalf("unexpected error: %v", err)
	}
}
