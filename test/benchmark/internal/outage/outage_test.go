package outage

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

func TestOutageCancellation(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	observation := <-Start(ctx, Settings{
		Signals:  100,
		Duration: time.Minute,
	}, io.Discard)
	if !errors.Is(observation.Err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", observation.Err)
	}
}

func TestOutageProgress(t *testing.T) {
	t.Parallel()
	result := &benchreport.OutageResult{}

	if err := recordProgress(result, []byte("25 1.5"), 100); err != nil {
		t.Fatal(err)
	}

	if err := recordProgress(result, []byte("100 0"), 100); err != nil {
		t.Fatal(err)
	}

	if result.Signals != 100 || result.PeakLagSeconds != 1.5 {
		t.Fatalf("unexpected progress: %+v", result)
	}

	if err := recordProgress(result, []byte("99 0"), 100); err == nil {
		t.Fatal("expected decreasing progress to fail")
	}

	if err := recordProgress(result, []byte("101 0"), 100); err == nil {
		t.Fatal("expected excessive progress to fail")
	}
}

func TestVerifyBatchCalls(t *testing.T) {
	t.Parallel()
	config := Settings{
		Signals:           203,
		ExpectedBatchSize: 100,
	}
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
	result := &benchreport.OutageResult{Signals: 25}

	err := drainOutage(context.Background(), 100, result, io.Discard, func(context.Context) ([]byte, error) {
		return nil, context.DeadlineExceeded
	})
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "25 of 100") {
		t.Fatalf("unexpected error: %v", err)
	}
}
