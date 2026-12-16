// Package outage admits and verifies the scheduler outage workload.
package outage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"time"

	benchconfig "github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/postgres"
	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
	"github.com/containeroo/echo/test/internal/docker"
)

// Settings describes the isolated scheduler outage workload.
type Settings struct {
	// Signals is the number of waiting signals to arm.
	Signals int
	// ExpectedBatchSize optionally checks the minimum number of processing calls.
	ExpectedBatchSize int
	// Duration bounds the observation window.
	Duration time.Duration
	// Container identifies the disposable PostgreSQL database.
	Container string
}

const (
	// outageSampleInterval spaces observations of committed scheduler progress.
	outageSampleInterval = 500 * time.Millisecond
	// outageProgressInterval limits progress logging during a long outage.
	outageProgressInterval = 5 * time.Second
	// outageAdmissionSQL arms the separate waiting population with a shared, immediately due deadline.
	outageAdmissionSQL = `
WITH armed AS (
    UPDATE signal_state SET last_ping = statement_timestamp() - interval '25 hours'
    WHERE id IN (SELECT id FROM signals WHERE group_id = (SELECT id FROM groups WHERE slug = 'benchmark-outage'))
      AND last_ping IS NULL AND NOT alerting
    RETURNING id
)
SELECT count(*) FROM armed`
	// outageProgressSQL reads committed progress and oldest outstanding schedule lag in one statement.
	outageProgressSQL = `
SELECT count(*) FILTER (WHERE alerting),
       coalesce(greatest(extract(epoch FROM (statement_timestamp() - (min(schedule_deadline) FILTER (WHERE NOT alerting)))), 0), 0)
FROM signals JOIN signal_state USING (id) WHERE group_id = (SELECT id FROM groups WHERE slug = 'benchmark-outage')`
	// outageVerificationSQL verifies that every outage signal has exactly one missing event and no healthy signal is missing.
	outageVerificationSQL = `
SELECT count(*), count(DISTINCT e.signal_id),
       (SELECT count(*) FROM signal_state WHERE alerting)
FROM signal_events e JOIN signals s ON s.id = e.signal_id
WHERE s.group_id = (SELECT id FROM groups WHERE slug = 'benchmark-outage') AND e.kind = 'missing'`
)

// Observation transfers an optional completed outage measurement or error.
type Observation struct {
	// Result describes verified progress observed during the load window.
	Result *benchreport.OutageResult
	// Err reports failed admission or incomplete processing.
	Err error
}

// Start runs the outage fixture alongside the existing HTTP measurement, or returns an empty observation.
func Start(ctx context.Context, settings Settings, output io.Writer) <-chan Observation {
	done := make(chan Observation, 1)
	if settings.Signals == 0 {
		done <- Observation{}
		return done
	}
	go func() {
		ctx, cancel := context.WithTimeout(ctx, settings.Duration)
		defer cancel()

		result, err := observeOutage(ctx, settings, output)
		done <- Observation{
			Result: result,
			Err:    err,
		}
	}()
	return done
}

// observeOutage admits all waiting outage signals and samples committed progress until the population is missing.
func observeOutage(ctx context.Context, settings Settings, output io.Writer) (*benchreport.OutageResult, error) {
	if err := waitOutage(ctx, benchconfig.OutageStartDelay); err != nil {
		return nil, err
	}

	start := time.Now()
	_, _ = fmt.Fprintf(output, "Outage: admitting %d signals\n", settings.Signals)

	if err := admitOutage(ctx, settings); err != nil {
		return nil, fmt.Errorf("outage admission: %w", err)
	}

	result := &benchreport.OutageResult{AdmissionSeconds: time.Since(start).Seconds()}
	_, _ = fmt.Fprintf(output, "Outage: admission committed in %.3fs\n", result.AdmissionSeconds)

	if err := drainOutage(ctx, settings.Signals, result, output, func(ctx context.Context) ([]byte, error) {
		return postgres.Query(ctx, settings.Container, outageProgressSQL)
	}); err != nil {
		return nil, err
	}

	result.CompletionSeconds = time.Since(start).Seconds()
	return result, nil
}

// admitOutage verifies that the entire waiting population was armed in the fixture transaction.
func admitOutage(ctx context.Context, settings Settings) error {
	output, err := postgres.Query(ctx, settings.Container, outageAdmissionSQL)
	if err != nil {
		return err
	}

	var admitted int

	if _, err := fmt.Sscan(string(output), &admitted); err != nil {
		return fmt.Errorf("decode outage admission: %w", err)
	}

	if admitted != settings.Signals {
		return fmt.Errorf("outage admitted %d signals, expected %d", admitted, settings.Signals)
	}
	return nil
}

// drainOutage samples committed progress until all expected signals have become missing.
func drainOutage(
	ctx context.Context,
	expected int,
	result *benchreport.OutageResult,
	output io.Writer,
	query func(context.Context) ([]byte, error),
) error {
	var nextLog time.Time
	for {
		data, err := query(ctx)
		if err != nil {
			return fmt.Errorf("outage progress: last observed %d of %d signals missing: %w", result.Signals, expected, err)
		}

		if err := recordProgress(result, data, expected); err != nil {
			return err
		}

		now := time.Now()
		if result.Signals == expected || !now.Before(nextLog) {
			_, _ = fmt.Fprintf(
				output,
				"Outage: %d/%d signals committed missing | max sampled lag %.3fs\n",
				result.Signals,
				expected,
				result.PeakLagSeconds,
			)
			nextLog = now.Add(outageProgressInterval)
		}
		if result.Signals == expected {
			return nil
		}

		if err := waitOutage(ctx, outageSampleInterval); err != nil {
			return fmt.Errorf("outage incomplete: %d of %d signals missing: %w", result.Signals, expected, err)
		}
	}
}

// recordProgress validates a monotonic observation and retains the largest sampled lag.
func recordProgress(r *benchreport.OutageResult, output []byte, expected int) error {
	var missing int
	var lag float64

	if _, err := fmt.Sscan(string(output), &missing, &lag); err != nil {
		return fmt.Errorf("decode outage progress: %w", err)
	}

	if missing < r.Signals || missing > expected || lag < 0 || math.IsNaN(lag) || math.IsInf(lag, 0) {
		return errors.New("invalid outage progress observation")
	}
	r.Signals = missing
	r.PeakLagSeconds = max(r.PeakLagSeconds, lag)
	return nil
}

// waitOutage waits for a fixture timer without delaying cancellation.
func waitOutage(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Verify checks committed scheduler counts and event uniqueness outside the measured window.
func Verify(ctx context.Context, settings Settings, counters map[string]float64) error {
	if counters["echo_scheduler_processed_signals_total"] != float64(settings.Signals) {
		return errors.New("outage scheduler processed count differs from the seeded population")
	}

	if err := verifyBatchCalls(settings, counters); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, docker.CommandTimeout)
	defer cancel()

	output, err := postgres.Query(ctx, settings.Container, outageVerificationSQL)
	if err != nil {
		return err
	}

	var events, distinct, missing int

	if _, err := fmt.Sscan(string(output), &events, &distinct, &missing); err != nil {
		return fmt.Errorf("decode outage verification: %w", err)
	}

	if events != settings.Signals || distinct != events || missing != events {
		return fmt.Errorf(
			"outage verification: expected %d unique missing events and states, got %d events, %d distinct signals, %d missing states",
			settings.Signals,
			events,
			distinct,
			missing,
		)
	}
	return nil
}

// verifyBatchCalls rejects a claimed bounded run with too few deadline-processing calls.
// A sufficient count is necessary but does not prove that every transaction obeyed the limit.
func verifyBatchCalls(settings Settings, counters map[string]float64) error {
	if settings.ExpectedBatchSize == 0 {
		return nil
	}
	minimum := (settings.Signals-1)/settings.ExpectedBatchSize + 1
	calls, ok := counters["echo_scheduler_process_duration_seconds_count"]
	if !ok || calls < float64(minimum) {
		return fmt.Errorf(
			"expected at least %d scheduler processing calls for %d outage signals with batch size %d; "+
				"observed %.0f (verify deployed scheduler code)",
			minimum,
			settings.Signals,
			settings.ExpectedBatchSize,
			calls,
		)
	}
	return nil
}
