package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/protocol"
)

// runFailureDeadline is the earliest enabled hard deadline; PostgreSQL LEAST ignores NULL values.
const runFailureDeadline = `least(r.deadline, r.heartbeat_deadline, r.progress_deadline)`

// runTimeoutReason uses a stable precedence for simultaneous deadlines.
const runTimeoutReason = `CASE WHEN r.deadline = ` + runFailureDeadline + ` THEN 'Runtime exceeded'
    WHEN r.heartbeat_deadline = ` + runFailureDeadline + ` THEN 'Execution heartbeat expired'
    ELSE 'Execution progress stalled' END`

// executionDeadline converts a disabled limit to NULL.
func executionDeadline(now time.Time, limit time.Duration) *time.Time {
	if limit <= 0 {
		return nil
	}
	at := now.Add(limit)
	return &at
}

// updateRunProgress renews only the deadlines for the addressed active run.
func updateRunProgress(ctx context.Context, tx pgx.Tx, run signal.Run, report protocol.RunReport, now time.Time) error {
	if run.ID == 0 {
		return signal.ErrUnknown
	}
	if run.Outcome != signal.RunRunning {
		return nil
	}
	_, err := tx.Exec(ctx, `
UPDATE signal_runs SET last_heartbeat_at = $2,
    heartbeat_deadline = CASE WHEN heartbeat_timeout_ns > 0 THEN $2::timestamptz + (heartbeat_timeout_ns::float8 / 1000) * interval '1 microsecond' END,
    last_progress_at = CASE WHEN $3 THEN $2 ELSE last_progress_at END,
    progress_deadline = CASE WHEN $3 AND progress_timeout_ns > 0 THEN $2::timestamptz + (progress_timeout_ns::float8 / 1000) * interval '1 microsecond' ELSE progress_deadline END,
    progress_message = CASE WHEN $3 AND $4 <> '' THEN $4 ELSE progress_message END
WHERE id = $1
`, run.ID, now, report.Action == protocol.RunProgress, report.ProgressMessage)
	return err
}

// warnSlowRuns records at most one warning per active execution without modifying health.
func warnSlowRuns(ctx context.Context, tx pgx.Tx, state *reportState, now time.Time) error {
	rows, err := tx.Query(ctx, `
UPDATE signal_runs r SET warned_at = warning_deadline
WHERE r.signal_id = $1 AND r.outcome = 'running' AND r.warned_at IS NULL
    AND r.warning_deadline <= $2 AND (`+runFailureDeadline+` IS NULL OR `+runFailureDeadline+` > $2)
RETURNING warned_at
`, state.id, now)
	if err != nil {
		return err
	}
	warnings, err := pgx.CollectRows(rows, pgx.RowTo[time.Time])
	if err != nil {
		return err
	}
	for _, at := range warnings {
		if err := recordEvent(ctx, tx, signal.Event{
			SignalID: state.id,
			Kind:     signal.EventRuntimeWarning,
			Reason:   "Runtime warning threshold exceeded",
			At:       at,
		}); err != nil {
			return err
		}
	}
	return nil
}
