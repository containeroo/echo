package load

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestMeasure(t *testing.T) {
	t.Parallel()

	t.Run("drains every worker before merging results", func(t *testing.T) {
		t.Parallel()

		const concurrency = 32
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		transport := &blockingTransport{
			started: make(chan struct{}, concurrency),
			release: make(chan struct{}),
		}
		client := &http.Client{Transport: transport}
		finished := make(chan *Result, 1)
		go func() {
			measured := MeasureWithTimeline(ctx, client, [][]string{{"http://localhost/ping/test"}}, concurrency, time.Minute, 1)
			finished <- &measured
		}()

		// Hold every worker's first request until admission has stopped.
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		for range concurrency {
			select {
			case <-transport.started:
			case <-timer.C:
				cancel()
				close(transport.release)
				t.Fatal("workers did not start")
			}
		}
		cancel()
		close(transport.release)

		select {
		case got := <-finished:
			if got.Successful != concurrency || got.Failed() != 0 {
				t.Fatalf(
					"expected %d successes and no failures, got %d successes and %d failures",
					concurrency,
					got.Successful,
					got.Failed(),
				)
			}
			var samples int64
			for _, count := range got.histogram {
				samples += count
			}
			var timelineTotal int64
			for _, count := range got.SuccessfulPerSecond {
				timelineTotal += count
			}
			if timelineTotal != concurrency || got.StartedAt.IsZero() {
				t.Fatalf("timeline does not match acknowledged requests: %d", timelineTotal)
			}
			if samples != concurrency {
				t.Fatalf("expected %d latency samples, got %d", concurrency, samples)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("measurement did not drain")
		}
	})
}

// blockingTransport holds admitted requests until the test releases them.
type blockingTransport struct {
	// started receives one notification per admitted request.
	started chan struct{}
	// release unblocks all pending requests.
	release chan struct{}
}

// RoundTrip simulates an acknowledged request that completes after admission stops.
func (t *blockingTransport) RoundTrip(_ *http.Request) (*http.Response, error) {
	t.started <- struct{}{}
	<-t.release
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader("OK\n")),
	}, nil
}
