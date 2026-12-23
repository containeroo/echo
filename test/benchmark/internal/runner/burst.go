package runner

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/load"
	"github.com/containeroo/echo/test/benchmark/internal/postgres"
	"github.com/containeroo/echo/test/benchmark/internal/report"
)

const (
	// burstPollInterval defines the burst poll interval.
	burstPollInterval = 100 * time.Millisecond
)

// A matching total alone cannot distinguish one duplicate from one omitted signal.
const burstCoverageSQL = `
SELECT count(*) FILTER (WHERE ping_sequence = 1),
       count(*) FILTER (WHERE ping_sequence > 1),
       (SELECT count(*) FROM signal_events WHERE kind = 'missing')
FROM signal_state`

// checkBurst prints queue and timing data before checking database coverage.
func checkBurst(ctx context.Context, cfg config.Config, signals int, result *load.Result, before, after measurementSnapshot, out *report.Writer) error {
	b := result.Burst
	window := cfg.Workload.Duration
	out.Printf("\nBurst target: %.0f pings/sec for %s\n", float64(signals)/window.Seconds(), window)
	out.Printf("Started / acknowledged in window: %d / %d of %d\n", b.Started, b.Acknowledged, signals)
	out.Printf("Max start lag / drain past window / tail after last start: %s / %s / %s\n", b.MaxLag.Round(time.Microsecond), b.Drain.Round(time.Microsecond), b.Tail.Round(time.Microsecond))
	out.Printf("All ingestion replicas ready after drain: %s\n", b.ReadyAfterDrain.Round(time.Microsecond))

	delta := func(key string) float64 {
		var total float64
		for i, values := range before.metrics {
			total += after.metrics[i][key] - values[key]
		}
		return total
	}
	out.Printf("Database commits / rejected pings: %d / %.0f\n", after.pings.Total()-before.pings.Total(), delta("echo_ingestion_rejected_pings_total"))
	if count := delta("echo_ingestion_queue_wait_seconds_count"); count > 0 {
		out.Printf("Mean ingestion queue wait: %.3f ms\n", 1000*delta("echo_ingestion_queue_wait_seconds_sum")/count)
	}
	data, err := postgres.Query(ctx, cfg.Database.Container, burstCoverageSQL)
	if err != nil {
		return err
	}
	return verifyBurstCoverage(string(data), signals, result.Successful, out)
}

// verifyBurstCoverage requires one ping per signal and no Missing events.
func verifyBurstCoverage(data string, signals int, successful int64, out *report.Writer) error {
	var once, duplicates, missing int
	if _, err := fmt.Sscan(data, &once, &duplicates, &missing); err != nil {
		return fmt.Errorf("read burst coverage: %w", err)
	}
	out.Printf("Signals pinged once / more than once / unexpected Missing events: %d / %d / %d\n", once, duplicates, missing)
	if once != signals || duplicates != 0 || missing != 0 || successful != int64(signals) {
		return fmt.Errorf("expected exactly one acknowledged ping per signal and no Missing events")
	}
	return nil
}

// measureBurst checks readiness after the load worker drains, outside its latency histogram.
func measureBurst(ctx context.Context, session load.Session, cfg config.Config) (load.Result, error) {
	result, err := session.Burst(ctx, cfg.Workload.Duration)
	if err != nil {
		return result, err
	}
	if result.Burst == nil {
		return result, fmt.Errorf("missing burst timings")
	}
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	client := load.NewClient(len(cfg.Replicas))
	defer client.CloseIdleConnections()
	for !ingestionReady(ctx, client, cfg.Replicas) {
		select {
		case <-ctx.Done():
			return result, fmt.Errorf("ingestion readiness after burst: %w", ctx.Err())
		case <-time.After(burstPollInterval):
		}
	}
	result.Burst.ReadyAfterDrain = time.Since(start)
	return result, nil
}

// ingestionReady requires a successful management probe on every ingestion listener.
func ingestionReady(ctx context.Context, client *http.Client, replicas []config.Replica) bool {
	for _, replica := range replicas {
		url := strings.TrimSuffix(replica.MetricsURL, "/metrics") + "/readyz"
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return false
		}
		resp, err := client.Do(req)
		if err != nil {
			return false
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			return false
		}
	}
	return true
}
