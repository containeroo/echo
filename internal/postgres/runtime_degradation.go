package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/containeroo/echo/internal/signal"
)

// completeMeasuredRun records health first, then evaluates the separate runtime warning in the same transaction.
func completeMeasuredRun(ctx context.Context, tx pgx.Tx, state *reportState, run signal.Run, now time.Time, summary string) error {
	if err := completeStartedRun(ctx, tx, state, *run.StartedAt, now, summary); err != nil {
		return err
	}
	if !state.degradation.Enabled() {
		return nil
	}
	return evaluateRuntime(ctx, tx, state, run, now)
}

// evaluateRuntime compares a successful measured run with its preceding successful completions.
func evaluateRuntime(ctx context.Context, tx pgx.Tx, state *reportState, run signal.Run, now time.Time) error {
	previous, resetAfter, err := readDegradation(ctx, tx, state.id)
	if err != nil {
		return err
	}
	// An execution already started before the reset is history, not a new sample.
	if run.ID <= resetAfter {
		return nil
	}
	baseline, ready, err := runtimeComparisonBaseline(ctx, tx, state.id, run.ID, resetAfter, previous)
	if err != nil || !ready {
		return err
	}
	runtime := max(0, now.Sub(*run.StartedAt))
	anomaly := state.degradation.Anomalous(runtime, baseline)
	if _, err := tx.Exec(ctx, `
UPDATE signal_runs SET runtime_baseline_ns = $2, runtime_anomaly = $3
WHERE id = $1
`, run.ID, baseline.Nanoseconds(), anomaly); err != nil {
		return err
	}
	return observeRuntime(ctx, tx, state, previous, now, runtime, baseline, anomaly)
}

// runtimeComparisonBaseline holds the first anomalous baseline so a sustained slowdown cannot recover merely by shifting the median.
func runtimeComparisonBaseline(ctx context.Context, tx pgx.Tx, id string, current, resetAfter int64, previous signal.DegradationState) (time.Duration, bool, error) {
	if previous.Streak > 0 {
		return previous.Reference, true, nil
	}
	samples, err := previousSuccessfulRuntimes(ctx, tx, id, current, resetAfter)
	if err != nil {
		return 0, false, err
	}
	baseline, ready := signal.RuntimeBaseline(samples)
	return baseline, ready, nil
}

// previousSuccessfulRuntimes excludes the just-persisted run and reads at most thirty measured successes.
func previousSuccessfulRuntimes(ctx context.Context, tx pgx.Tx, id string, current, resetAfter int64) ([]time.Duration, error) {
	rows, err := tx.Query(ctx, `
SELECT started_at, finished_at
FROM signal_runs
WHERE signal_id = $1 AND id <> $2 AND id > $4 AND outcome = 'success'
    AND started_at IS NOT NULL AND finished_at IS NOT NULL
ORDER BY finished_at DESC, id DESC LIMIT $3
`, id, current, signal.RuntimeBaselineWindow, resetAfter)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (time.Duration, error) {
		var started, finished time.Time
		err := row.Scan(&started, &finished)
		return max(0, finished.Sub(started)), err
	})
}

// readDegradation reads the persisted streak and sample cutoff under the signal lock.
func readDegradation(ctx context.Context, tx pgx.Tx, id string) (signal.DegradationState, int64, error) {
	var previous signal.DegradationState
	var resetAfter int64
	err := tx.QueryRow(ctx, `
SELECT coalesce(d.streak, 0), coalesce(d.active, false),
    coalesce(d.reference_baseline_ns, 0), s.runtime_baseline_reset_after
FROM signals s LEFT JOIN signal_degradation d ON d.signal_id = s.id
WHERE s.id = $1
`, id).Scan(&previous.Streak, &previous.Active, (*int64)(&previous.Reference), &resetAfter)
	return previous, resetAfter, err
}

// observeRuntime updates the persistent detector and enqueues only transition events while holding the signal lock.
func observeRuntime(ctx context.Context, tx pgx.Tx, state *reportState, previous signal.DegradationState, now time.Time, runtime, baseline time.Duration, anomaly bool) error {
	next, kind := previous.Observe(state.degradation, anomaly, baseline)
	if next != previous {
		if err := persistDegradation(ctx, tx, state.id, next); err != nil {
			return err
		}
	}
	if kind == "" {
		return nil
	}
	return recordEvent(ctx, tx, signal.Event{
		SignalID: state.id,
		Kind:     kind,
		At:       now,
		Reason:   fmt.Sprintf("Runtime %s; comparison baseline %s (%d%% and %s thresholds)", runtime.Round(time.Millisecond), baseline.Round(time.Millisecond), state.degradation.Percent, state.degradation.Minimum),
	})
}

// persistDegradation stores only the bounded streak and alert state, independently of retained history.
func persistDegradation(ctx context.Context, tx pgx.Tx, id string, state signal.DegradationState) error {
	if state == (signal.DegradationState{}) {
		_, err := tx.Exec(ctx, `DELETE FROM signal_degradation WHERE signal_id = $1`, id)
		return err
	}
	_, err := tx.Exec(ctx, `
INSERT INTO signal_degradation (signal_id, streak, active, reference_baseline_ns)
VALUES ($1, $2, $3, $4)
ON CONFLICT (signal_id) DO UPDATE SET streak = excluded.streak, active = excluded.active,
    reference_baseline_ns = excluded.reference_baseline_ns
`, id, state.Streak, state.Active, state.Reference.Nanoseconds())
	return err
}
