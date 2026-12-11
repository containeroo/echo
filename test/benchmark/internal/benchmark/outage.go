package benchmark

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strings"
	"time"
)

const (
	// outageStartDelay allows measured ping traffic to begin before the outage is admitted.
	outageStartDelay = time.Second
	// outageSampleInterval spaces observations of committed scheduler progress.
	outageSampleInterval = 500 * time.Millisecond
	// outageProgressInterval limits progress logging during a long outage.
	outageProgressInterval = 5 * time.Second
	// outageAdmissionSQL arms the separate waiting population with a shared, immediately due deadline.
	outageAdmissionSQL = `
WITH armed AS (
    UPDATE signals SET last_ping = statement_timestamp() - interval '25 hours'
    WHERE group_id = (SELECT id FROM groups WHERE slug = 'benchmark-outage')
      AND last_ping IS NULL AND NOT alerting
    RETURNING id
)
SELECT count(*) FROM armed`
	// outageProgressSQL reads committed progress and oldest outstanding schedule lag in one statement.
	outageProgressSQL = `
SELECT count(*) FILTER (WHERE alerting),
       coalesce(greatest(extract(epoch FROM (statement_timestamp() - (min(schedule_deadline) FILTER (WHERE NOT alerting)))), 0), 0)
FROM signals WHERE group_id = (SELECT id FROM groups WHERE slug = 'benchmark-outage')`
	// outageVerificationSQL verifies that every outage signal has exactly one missing event and no healthy signal is missing.
	outageVerificationSQL = `
SELECT count(*), count(DISTINCT e.signal_id),
       (SELECT count(*) FROM signals WHERE alerting)
FROM signal_events e JOIN signals s ON s.id = e.signal_id
WHERE s.group_id = (SELECT id FROM groups WHERE slug = 'benchmark-outage') AND e.kind = 'missing'`
)

// OutageResult records externally observed committed progress, including fixture admission and sampling overhead.
type OutageResult struct {
	// Signals counts signals observed in the committed missing state.
	Signals int `json:"signals"`
	// AdmissionSeconds includes the bulk update transaction and Docker command overhead.
	AdmissionSeconds float64 `json:"admission_seconds"`
	// CompletionSeconds measures from admission start until all missing states are observed.
	CompletionSeconds float64 `json:"completion_seconds"`
	// PeakLagSeconds is the maximum sampled outstanding deadline age, not an exact maximum.
	PeakLagSeconds float64 `json:"peak_lag_seconds"`
}

// verified rejects missing or inconsistent outage measurements.
func (r *OutageResult) verified(expected int) bool {
	return r != nil && r.Signals == expected && r.AdmissionSeconds > 0 &&
		r.CompletionSeconds >= r.AdmissionSeconds && r.PeakLagSeconds >= 0 &&
		!math.IsInf(r.CompletionSeconds, 0) && !math.IsInf(r.PeakLagSeconds, 0)
}

// verifiedOutage checks the saved observation against the committed scheduler counter.
func (r Report) verifiedOutage() bool {
	return r.Outage.verified(r.Workload.OutageSignals) &&
		r.Counters["echo_scheduler_processed_signals_total"] == float64(r.Workload.OutageSignals)
}

// outageObservation transfers an optional completed outage measurement or error.
type outageObservation struct {
	// result describes verified progress observed during the load window.
	result *OutageResult
	// err reports failed admission or incomplete processing.
	err error
}

// startOutage runs the outage fixture alongside the existing HTTP measurement, or returns an empty observation.
func startOutage(ctx context.Context, config Config, output io.Writer) <-chan outageObservation {
	done := make(chan outageObservation, 1)
	if config.OutageSignals == 0 {
		done <- outageObservation{}
		return done
	}
	go func() {
		ctx, cancel := context.WithTimeout(ctx, config.Duration)
		defer cancel()
		result, err := observeOutage(ctx, config, output)
		done <- outageObservation{result: result, err: err}
	}()
	return done
}

// observeOutage admits all waiting outage signals and samples committed progress until the population is missing.
func observeOutage(ctx context.Context, config Config, output io.Writer) (*OutageResult, error) {
	if err := waitOutage(ctx, outageStartDelay); err != nil {
		return nil, err
	}
	start := time.Now()
	_, _ = fmt.Fprintf(output, "Outage: admitting %d signals\n", config.OutageSignals)
	if err := admitOutage(ctx, config); err != nil {
		return nil, fmt.Errorf("outage admission: %w", err)
	}
	result := &OutageResult{AdmissionSeconds: time.Since(start).Seconds()}
	_, _ = fmt.Fprintf(output, "Outage: admission committed in %.3fs\n", result.AdmissionSeconds)
	if err := drainOutage(ctx, config.OutageSignals, result, output, func(ctx context.Context) ([]byte, error) {
		return queryOutage(ctx, config.PostgresContainer, outageProgressSQL)
	}); err != nil {
		return nil, err
	}
	result.CompletionSeconds = time.Since(start).Seconds()
	return result, nil
}

// admitOutage verifies that the entire waiting population was armed in the fixture transaction.
func admitOutage(ctx context.Context, config Config) error {
	output, err := queryOutage(ctx, config.PostgresContainer, outageAdmissionSQL)
	if err != nil {
		return err
	}
	var admitted int
	if _, err := fmt.Sscan(string(output), &admitted); err != nil {
		return fmt.Errorf("decode outage admission: %w", err)
	}
	if admitted != config.OutageSignals {
		return fmt.Errorf("outage admitted %d signals, expected %d", admitted, config.OutageSignals)
	}
	return nil
}

// drainOutage samples committed progress until all expected signals have become missing.
func drainOutage(ctx context.Context, expected int, result *OutageResult, output io.Writer, query func(context.Context) ([]byte, error)) error {
	var nextLog time.Time
	for {
		data, err := query(ctx)
		if err != nil {
			return fmt.Errorf("outage progress: last observed %d of %d signals missing: %w", result.Signals, expected, err)
		}
		if err := result.recordProgress(data, expected); err != nil {
			return err
		}
		now := time.Now()
		if result.Signals == expected || !now.Before(nextLog) {
			_, _ = fmt.Fprintf(output, "Outage: %d/%d signals committed missing | max sampled lag %.3fs\n", result.Signals, expected, result.PeakLagSeconds)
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
func (r *OutageResult) recordProgress(output []byte, expected int) error {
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

// queryOutage executes fixture SQL with the supplied phase context rather than a short diagnostic timeout.
func queryOutage(ctx context.Context, container, query string) ([]byte, error) {
	output, err := exec.CommandContext(ctx, "docker", "exec", container, "psql", "-X", "-qAt", "-F", " ", "-v", "ON_ERROR_STOP=1", "-U", "postgres", "-d", "postgres", "-c", query).Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("outage SQL: %w", ctx.Err())
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil, fmt.Errorf("outage SQL: %w: %s", err, strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, fmt.Errorf("outage SQL: %w", err)
	}
	return output, nil
}

// verifyOutage checks committed scheduler counts and event uniqueness outside the measured window.
func verifyOutage(ctx context.Context, config Config, counters map[string]float64) error {
	if counters["echo_scheduler_processed_signals_total"] != float64(config.OutageSignals) {
		return errors.New("outage scheduler processed count differs from the seeded population")
	}
	if err := verifyBatchCalls(config, counters); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, dockerCommandTimeout)
	defer cancel()
	output, err := queryOutage(ctx, config.PostgresContainer, outageVerificationSQL)
	if err != nil {
		return err
	}
	var events, distinct, missing int
	if _, err := fmt.Sscan(string(output), &events, &distinct, &missing); err != nil {
		return fmt.Errorf("decode outage verification: %w", err)
	}
	if events != config.OutageSignals || distinct != events || missing != events {
		return fmt.Errorf("outage verification: expected %d unique missing events and states, got %d events, %d distinct signals, %d missing states", config.OutageSignals, events, distinct, missing)
	}
	return nil
}

// verifyBatchCalls rejects a claimed bounded run with too few deadline-processing calls.
// A sufficient count is necessary but does not prove that every transaction obeyed the limit.
func verifyBatchCalls(config Config, counters map[string]float64) error {
	if config.ExpectedBatchSize == 0 {
		return nil
	}
	minimum := (config.OutageSignals-1)/config.ExpectedBatchSize + 1
	calls, ok := counters["echo_scheduler_process_duration_seconds_count"]
	if !ok || calls < float64(minimum) {
		return fmt.Errorf("expected at least %d scheduler processing calls for %d outage signals with batch size %d; observed %.0f (verify deployed scheduler code)", minimum, config.OutageSignals, config.ExpectedBatchSize, calls)
	}
	return nil
}
