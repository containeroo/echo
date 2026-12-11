package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/containeroo/echo/internal/signal"
)

// recordEvent persists a signal event and enqueues notifications for eligible events.
func recordEvent(ctx context.Context, tx pgx.Tx, id string, kind signal.EventKind, reason string, now time.Time, outageStart *time.Time) error {
	return recordEventWithMessage(ctx, tx, id, kind, reason, "", now, outageStart)
}

// recordEventWithMessage snapshots a failure diagnostic together with the lifecycle event and its deliveries.
func recordEventWithMessage(ctx context.Context, tx pgx.Tx, id string, kind signal.EventKind, reason, message string, now time.Time, outageStart *time.Time) error {
	return recordEventWithText(ctx, tx, id, kind, reason, message, "", now, outageStart)
}

// recordEventWithSummary snapshots a successful completion summary with its lifecycle event.
func recordEventWithSummary(ctx context.Context, tx pgx.Tx, id string, kind signal.EventKind, reason, summary string, now time.Time, outageStart *time.Time) error {
	return recordEventWithText(ctx, tx, id, kind, reason, "", summary, now, outageStart)
}

// recordEventWithText persists optional report text and enqueues eligible notifications atomically.
func recordEventWithText(ctx context.Context, tx pgx.Tx, id string, kind signal.EventKind, reason, message, summary string, now time.Time, outageStart *time.Time) error {
	var event int64
	err := tx.QueryRow(ctx, `
INSERT INTO signal_events (signal_id, kind, occurred_at, reason, outage_start, failure_message, execution_summary)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id
`, id, kind, now, reason, outageStart, message, summary).Scan(&event)
	if err != nil {
		return err
	}

	if !kind.Notifies() {
		return nil
	}

	// Snapshot schedule and ping context now so a delayed delivery cannot describe a later schedule.
	_, err = tx.Exec(ctx, `
WITH snapshot AS (
    UPDATE signal_events
    SET schedule_every_ns = expected_every_ns,
        schedule_grace_ns = grace_period_ns,
        schedule_cron = cron,
        schedule_timezone = timezone,
        last_ping_at = last_ping,
        next_expected_at = `+signalExpected+`
    FROM signals
    WHERE signal_events.id = $1 AND signals.id = $2
    RETURNING signal_events.id
)
INSERT INTO deliveries (event_id, receiver_id)
SELECT snapshot.id, sr.receiver_id
FROM snapshot
CROSS JOIN signal_receivers sr
JOIN receivers r ON r.id = sr.receiver_id
WHERE sr.signal_id = $2 AND sr.enabled
  AND (($3 IN ('missing', 'runtime_warning') AND NOT r.skip_missing)
    OR ($3 = 'restored' AND NOT r.skip_restored))
`, event, id, kind)
	return err
}

// shouldRecordMissingOnPing detects a missed deadline not yet recorded as an alert.
func shouldRecordMissingOnPing(alerting bool, schedule signal.Schedule, due *time.Time, now time.Time) bool {
	return !alerting && schedule.StatusDue(due, now) == signal.Missing
}

// Ping atomically records a ping and any associated recovery event.
func (s *Store) Ping(ctx context.Context, address, token string) error {
	return s.reportSignal(ctx, address, token, false)
}

// Fail atomically marks a signal missing without recording a successful ping.
func (s *Store) Fail(ctx context.Context, address, token string) error {
	return s.reportSignal(ctx, address, token, true)
}

// reportSignal routes legacy success and failure pings through execution tracking.
func (s *Store) reportSignal(ctx context.Context, address, token string, failed bool) error {
	report := signal.RunReport{Action: signal.RunSuccess}
	if failed {
		report.Action = signal.RunFailure
	}
	return s.ReportExecution(ctx, address, token, report)
}

// reportFailure records an explicit failure at the earliest known missed deadline.
func reportFailure(ctx context.Context, tx pgx.Tx, id string, alerting bool, schedule signal.Schedule, due *time.Time, now time.Time, message string) error {
	if shouldRecordMissingOnPing(alerting, schedule, due, now) {
		return failSignalWithMessage(ctx, tx, id, alerting, now, due.Add(schedule.GracePeriod), "Ping deadline exceeded", message)
	}
	return failSignalWithMessage(ctx, tx, id, alerting, now, now, "Explicit failure report", message)
}

// reportSuccess advances the schedule and records any overdue and recovery transitions.
func reportSuccess(
	ctx context.Context,
	tx pgx.Tx,
	id string,
	alerting bool,
	schedule signal.Schedule,
	due *time.Time,
	now time.Time,
	missingSince *time.Time,
	summary string,
) error {
	// A late successful ping must still record the missed deadline before restoring the signal.
	if shouldRecordMissingOnPing(alerting, schedule, due, now) {
		deadline := due.Add(schedule.GracePeriod)
		missingSince = &deadline
		if err := recordEvent(ctx, tx, id, signal.EventMissing, "Ping deadline exceeded", deadline, nil); err != nil {
			return err
		}

		alerting = true // ensure this same ping also records the recovery transition
	}

	nextDue, err := nextCronDue(schedule, now)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
UPDATE signals
SET last_ping = $2,
    schedule_anchor = NULL,
    cron_due = $3,
    alerting = false,
    missing_since = NULL,
    last_failure_at = NULL,
    failure_reason = ''
WHERE id = $1
`, id, now, nextDue)
	if err != nil {
		return err
	}

	if alerting {
		return recordEventWithSummary(ctx, tx, id, signal.EventRestored, "Successful ping", summary, now, missingSince)
	}

	return recordEventWithSummary(ctx, tx, id, signal.EventPing, "", summary, now, nil)
}

// nextCronDue returns a persisted deadline only for cron schedules.
func nextCronDue(schedule signal.Schedule, now time.Time) (*time.Time, error) {
	if schedule.Cron == "" {
		return nil, nil
	}
	next, err := schedule.NextCron(now)
	if err != nil {
		return nil, err
	}
	return &next, nil
}

// failSignal records a missing transition once while preserving the last successful ping.
func failSignal(ctx context.Context, tx pgx.Tx, id string, alerting bool, now, missingAt time.Time, reason string) error {
	return failSignalWithMessage(ctx, tx, id, alerting, now, missingAt, reason, "")
}

// failSignalWithMessage preserves the diagnostic for each explicit failure and the initial outage notification.
func failSignalWithMessage(ctx context.Context, tx pgx.Tx, id string, alerting bool, now, missingAt time.Time, reason, message string) error {
	if alerting {
		if _, err := tx.Exec(ctx, `UPDATE signals SET last_failure_at = greatest(last_failure_at, $2), failure_reason = $3 WHERE id = $1`, id, missingAt, reason); err != nil {
			return err
		}
		return recordEventWithMessage(ctx, tx, id, signal.EventFailure, reason, message, now, nil)
	}

	// Arm a previously waiting signal to satisfy the persisted lifecycle constraint.
	_, err := tx.Exec(ctx, `
UPDATE signals
SET alerting = true,
    missing_since = $3,
    last_failure_at = $3,
    failure_reason = $4,
    armed_at = CASE
        WHEN last_ping IS NULL THEN coalesce(armed_at, $2)
        ELSE armed_at
    END
WHERE id = $1
`, id, now, missingAt, reason)
	if err != nil {
		return err
	}

	if err := recordEventWithMessage(ctx, tx, id, signal.EventFailure, reason, message, now, nil); err != nil {
		return err
	}
	return recordEventWithMessage(ctx, tx, id, signal.EventMissing, reason, message, missingAt, nil)
}

// MarkMissing processes warnings and deadline breaches and returns the number of signals processed after commit.
func (s *Store) MarkMissing(ctx context.Context) (int, error) {
	var processed int
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
SELECT id FROM signals
WHERE pause_until <= $1
   OR (pause_mode = '' AND (
       (NOT alerting AND (`+signalDeadline+`) <= $1)
       OR EXISTS (SELECT 1 FROM signal_runs r WHERE r.signal_id = signals.id
                  AND r.outcome = 'running' AND (`+runFailureDeadline+` <= $1 OR (r.warned_at IS NULL AND r.warning_deadline <= $1)))
   ))
ORDER BY id
FOR UPDATE
`, time.Now())
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, id := range ids {
			state, err := loadReportState(ctx, tx, id, false)
			if err != nil {
				return err
			}
			if err := processDeadlines(ctx, tx, &state, time.Now().Truncate(time.Microsecond)); err != nil {
				return err
			}
		}
		processed = len(ids)
		return nil
	})
	if err != nil {
		return 0, err
	}
	return processed, nil
}

// signalExpected calculates the next expected ping timestamp in SQL.
const signalExpected = `
CASE
    WHEN cron <> '' THEN cron_due
    ELSE coalesce(schedule_anchor, last_ping, armed_at) + (expected_every_ns::float8 / 1000) * interval '1 microsecond'
END
`

// signalDeadline extends the expected ping timestamp by its grace period.
const signalDeadline = signalExpected + `
+ (grace_period_ns::float8 / 1000) * interval '1 microsecond'
`

// NextSignalDeadline returns the earliest pending schedule or execution deadline.
func (s *Store) NextSignalDeadline(ctx context.Context) (time.Time, error) {
	return s.nextDeadline(ctx, nextSignalDeadlineSQL)
}

// nextSignalDeadlineSQL is shared by the scheduler and its lag metric.
const nextSignalDeadlineSQL = `
SELECT min(deadline) FROM (
    SELECT (` + signalDeadline + `) AS deadline FROM signals WHERE NOT alerting AND pause_mode = ''
    UNION ALL
    SELECT ` + runFailureDeadline + ` FROM signal_runs r JOIN signals s ON s.id = r.signal_id
    WHERE r.outcome = 'running' AND s.pause_mode = ''
    UNION ALL
    SELECT r.warning_deadline FROM signal_runs r JOIN signals s ON s.id = r.signal_id
    WHERE r.outcome = 'running' AND r.warned_at IS NULL AND s.pause_mode = ''
    UNION ALL
    SELECT pause_until FROM signals WHERE pause_mode = 'timed'
) deadlines
`

// nextDeadline reads the earliest pending signal or delivery deadline.
func (s *Store) nextDeadline(ctx context.Context, query string) (time.Time, error) {
	var deadline *time.Time
	if err := s.db.QueryRow(ctx, query).Scan(&deadline); err != nil {
		return time.Time{}, err
	}

	if deadline == nil {
		return time.Time{}, nil
	}

	return *deadline, nil
}
