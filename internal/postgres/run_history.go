package postgres

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
)

const (
	// runHistoryLimit bounds the number of rows displayed in the execution overview.
	runHistoryLimit = 100
	// runChartLimit bounds the number of measured executions shown on the runtime chart.
	runChartLimit = 60
)

// ExecutionHistory reads a consistent, authorized snapshot of retained runs and runtime statistics.
func (s *Store) ExecutionHistory(ctx context.Context, id, window string) (signal.ExecutionHistory, error) {
	period, err := signal.ExecutionWindow(window)
	if err != nil {
		return signal.ExecutionHistory{}, err
	}

	scope := group.FromContext(ctx)
	if !isBrowserGroupHistoryScope(ctx, scope) {
		return signal.ExecutionHistory{}, group.ErrForbidden
	}
	if window == "" {
		window = "30d"
	}

	result := signal.ExecutionHistory{Now: time.Now(), Range: window}
	from := result.Now.Add(-period)

	err = pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := requireExecutionHistorySignal(ctx, tx, scope, id); err != nil {
			return err
		}

		return readExecutionHistory(ctx, tx, id, from, &result)
	})
	if err != nil {
		return signal.ExecutionHistory{}, err
	}

	return result, nil
}

// requireExecutionHistorySignal authorizes the group and verifies the signal belongs to it.
func requireExecutionHistorySignal(ctx context.Context, tx pgx.Tx, scope group.Scope, id string) error {
	if err := requireGroup(ctx, tx, scope.Actor, scope.GroupID, group.Viewer); err != nil {
		return err
	}

	var found string
	err := tx.QueryRow(ctx, `
SELECT id
FROM signals
WHERE id = $1::text::uuid
  AND group_id = $2
`, signalIDParameter(id), scope.GroupID).Scan(&found)
	if errors.Is(err, pgx.ErrNoRows) {
		return signal.ErrUnknown
	}
	return err
}

// readExecutionHistory loads statistics, recent runs and chart points from the same snapshot.
func readExecutionHistory(ctx context.Context, tx pgx.Tx, id string, from time.Time, result *signal.ExecutionHistory) error {
	var err error
	result.Statistics, err = runStatistics(ctx, tx, id, from, result.Now)
	if err != nil {
		return err
	}

	result.Runs, err = recentRuns(ctx, tx, id, from, result.Now)
	if err != nil {
		return err
	}

	result.Points, err = runPoints(ctx, tx, id, from, result.Now)
	return err
}

// runStatistics aggregates the complete retained window independently of the display row limit.
func runStatistics(ctx context.Context, tx pgx.Tx, id string, from, until time.Time) (signal.RunStatistics, error) {
	var result signal.RunStatistics
	var average, median, p95, minimum, maximum int64
	err := tx.QueryRow(ctx, `
WITH terminal AS (
    SELECT outcome, CASE WHEN outcome NOT IN ('timed_out', 'stalled') AND started_at IS NOT NULL
        THEN (extract(epoch FROM (finished_at - started_at)) * 1000000)::double precision END AS runtime_us
    FROM signal_runs
    WHERE signal_id = $1 AND finished_at >= $2 AND finished_at <= $3
)
SELECT count(*), count(*) FILTER (WHERE outcome = 'success'), count(runtime_us),
    coalesce(avg(runtime_us), 0)::bigint,
    coalesce(percentile_cont(0.5) WITHIN GROUP (ORDER BY runtime_us), 0)::bigint,
    coalesce(percentile_cont(0.95) WITHIN GROUP (ORDER BY runtime_us), 0)::bigint,
    coalesce(min(runtime_us), 0)::bigint, coalesce(max(runtime_us), 0)::bigint
FROM terminal
`, id, from, until).Scan(&result.Total, &result.Succeeded, &result.Measured, &average, &median, &p95, &minimum, &maximum)
	result.Average = (time.Duration(average) * time.Microsecond).Round(time.Millisecond)
	result.Median = (time.Duration(median) * time.Microsecond).Round(time.Millisecond)
	result.P95 = (time.Duration(p95) * time.Microsecond).Round(time.Millisecond)
	result.Minimum = (time.Duration(minimum) * time.Microsecond).Round(time.Millisecond)
	result.Maximum = (time.Duration(maximum) * time.Microsecond).Round(time.Millisecond)
	return result, err
}

// recentRuns selects running executions first, followed by the latest terminal runs in the window.
func recentRuns(ctx context.Context, tx pgx.Tx, id string, from, until time.Time) ([]signal.Run, error) {
	rows, err := tx.Query(ctx, `
SELECT id, coalesce(run_id::text, ''), started_at, finished_at, deadline, exit_code, outcome, failure_message, execution_summary, warning_deadline, warned_at, last_heartbeat_at, last_progress_at, heartbeat_deadline, progress_deadline, progress_message, timeout_reason, runtime_baseline_ns, runtime_anomaly
FROM signal_runs
WHERE signal_id = $1 AND (outcome = 'running' OR finished_at BETWEEN $2 AND $3)
ORDER BY finished_at DESC NULLS FIRST, started_at DESC NULLS LAST, id DESC
LIMIT $4
`, id, from, until, runHistoryLimit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (signal.Run, error) {
		var r signal.Run
		var baseline *int64
		err := row.Scan(&r.ID, &r.RunID, &r.StartedAt, &r.FinishedAt, &r.Deadline, &r.ExitCode, &r.Outcome, &r.FailureMessage, &r.ExecutionSummary, &r.WarningDeadline, &r.WarnedAt, &r.LastHeartbeatAt, &r.LastProgressAt, &r.HeartbeatDeadline, &r.ProgressDeadline, &r.ProgressMessage, &r.TimeoutReason, &baseline, &r.RuntimeAnomaly)
		r.RuntimeBaseline = runtimeBaselineDuration(baseline)
		return r, err
	})
}

// runPoints selects recent measured completions without including censored timeout durations.
func runPoints(ctx context.Context, tx pgx.Tx, id string, from, until time.Time) ([]signal.RunPoint, error) {
	rows, err := tx.Query(ctx, `
SELECT finished_at, (extract(epoch FROM (finished_at - started_at)) * 1000000)::bigint, outcome, runtime_baseline_ns, runtime_anomaly
FROM signal_runs
WHERE signal_id = $1 AND finished_at BETWEEN $2 AND $3 AND started_at IS NOT NULL AND outcome NOT IN ('timed_out', 'stalled')
ORDER BY finished_at DESC, id DESC LIMIT $4
`, id, from, until, runChartLimit)
	if err != nil {
		return nil, err
	}
	points, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (signal.RunPoint, error) {
		var point signal.RunPoint
		var micros int64
		var baseline *int64
		err := row.Scan(&point.At, &micros, &point.Outcome, &baseline, &point.RuntimeAnomaly)
		point.RuntimeBaseline = runtimeBaselineDuration(baseline)
		point.Duration = (time.Duration(micros) * time.Microsecond).Round(time.Millisecond)
		return point, err
	})
	slices.Reverse(points)
	return points, err
}

// runtimeBaselineDuration rounds the recorded comparison for display like the measured runtimes.
func runtimeBaselineDuration(value *int64) *time.Duration {
	if value == nil {
		return nil
	}
	duration := time.Duration(*value).Round(time.Millisecond)
	return &duration
}
