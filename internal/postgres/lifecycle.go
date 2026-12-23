package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/protocol"
)

// insertSignalEventSQL inserts an activity event with optional report text.
const insertSignalEventSQL = `
INSERT INTO signal_events (signal_id, kind, occurred_at, reason, outage_start, failure_message, execution_summary)
VALUES ($1, $2, $3, $4, $5, $6, $7)
`

// recordEvent persists a signal event and enqueues eligible notifications atomically.
func recordEvent(ctx context.Context, tx pgx.Tx, event signal.Event) error {
	var eventID int64
	err := tx.QueryRow(
		ctx,
		insertSignalEventSQL+`RETURNING id`,
		event.SignalID,
		event.Kind,
		event.At,
		event.Reason,
		event.OutageStart,
		event.FailureMessage,
		event.ExecutionSummary,
	).Scan(&eventID)
	if err != nil {
		return err
	}

	if !event.Kind.Notifies() {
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
    FROM signals JOIN signal_state USING (id)
    WHERE signal_events.id = $1 AND signals.id = $2
    RETURNING signal_events.id
)
INSERT INTO deliveries (event_id, receiver_id)
SELECT snapshot.id, sr.receiver_id
FROM snapshot
CROSS JOIN signal_receivers sr
JOIN receivers r ON r.id = sr.receiver_id
WHERE sr.signal_id = $2 AND sr.enabled
  AND (($3 IN ('missing', 'runtime_warning', 'runtime_degraded', 'metric_failed') AND NOT r.skip_missing)
    OR ($3 IN ('restored', 'runtime_recovered', 'metric_recovered') AND NOT r.skip_restored))
`, eventID, event.SignalID, event.Kind)
	return err
}

// shouldRecordMissingOnPing detects a missed deadline not yet recorded as an alert.
func shouldRecordMissingOnPing(alerting bool, schedule signal.Schedule, due *time.Time, now time.Time) bool {
	return !alerting && schedule.StatusDue(due, now) == signal.Missing
}

// Ping atomically records a ping and any associated recovery event.
func (s *Store) Ping(ctx context.Context, address, token string) error {
	if s.pingQueue != nil {
		return s.pingQueue.Submit(ctx, ingestion.Ping{Address: address, Token: token})
	}
	return s.ReportExecution(ctx, address, token, protocol.RunReport{Action: protocol.RunSuccess})
}

// Fail atomically marks a signal missing without recording a successful ping.
func (s *Store) Fail(ctx context.Context, address, token string) error {
	return s.ReportExecution(ctx, address, token, protocol.RunReport{Action: protocol.RunFailure})
}

// reportFailure records an explicit failure at the earliest known missed deadline.
func reportFailure(ctx context.Context, tx pgx.Tx, state *reportState, now time.Time, message string) error {
	failure := failureTransition{
		at:      now,
		reason:  "Explicit failure report",
		message: message,
	}
	if shouldRecordMissingOnPing(state.alerting, state.schedule, state.due, now) {
		failure.at = state.due.Add(state.schedule.GracePeriod)
		failure.reason = "Ping deadline exceeded"
	}
	return failSignal(ctx, tx, state, now, failure)
}

// updateSignalSuccessSQL advances a standalone success and clears persisted failure state.
const updateSignalSuccessSQL = `
UPDATE signal_state
SET last_ping = $2,
    schedule_anchor = NULL,
    cron_due = $3,
    alerting = false,
    missing_since = NULL,
    last_failure_at = NULL,
    failure_reason = ''
WHERE id = $1
`

// reportSuccess advances the schedule and records any overdue and recovery transitions.
func reportSuccess(ctx context.Context, tx pgx.Tx, state *reportState, now time.Time, summary string) error {
	alerting, missingSince := state.alerting, state.missingSince

	// A late successful ping must still record the missed deadline before restoring the signal.
	if shouldRecordMissingOnPing(alerting, state.schedule, state.due, now) {
		deadline := state.due.Add(state.schedule.GracePeriod)
		missingSince = &deadline
		if err := recordEvent(ctx, tx, signal.Event{
			SignalID: state.id,
			Kind:     signal.EventMissing,
			Reason:   "Ping deadline exceeded",
			At:       deadline,
		}); err != nil {
			return err
		}

		alerting = true // ensure this same ping also records the recovery transition
	}

	nextDue, err := nextCronDue(state.schedule, now)
	if err != nil {
		return err
	}

	tag, err := tx.Exec(ctx, updateSignalSuccessSQL, state.id, now, nextDue)
	if err != nil {
		return err
	}

	if err := checkPingRows("update signal", tag.RowsAffected(), 1); err != nil {
		return err
	}

	if alerting {
		return recordEvent(ctx, tx, signal.Event{
			SignalID:         state.id,
			Kind:             signal.EventRestored,
			Reason:           "Successful ping",
			At:               now,
			ExecutionSummary: summary,
			OutageStart:      missingSince,
		})
	}

	return recordEvent(ctx, tx, signal.Event{
		SignalID:         state.id,
		Kind:             signal.EventPing,
		At:               now,
		ExecutionSummary: summary,
	})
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

// failureTransition describes a reported failure and its effective outage timestamp.
type failureTransition struct {
	// at is the effective failure or missed deadline timestamp.
	at time.Time
	// reason describes why the signal failed.
	reason string
	// message is an optional authenticated failure diagnostic.
	message string
}

// failSignal records failures and the first missing transition without changing the last successful ping.
func failSignal(ctx context.Context, tx pgx.Tx, state *reportState, now time.Time, failure failureTransition) error {
	if state.alerting {
		if _, err := tx.Exec(ctx, `
UPDATE signal_state
SET last_failure_at = greatest(last_failure_at, $2), failure_reason = $3
WHERE id = $1
`, state.id, failure.at, failure.reason); err != nil {
			return err
		}
		return recordEvent(ctx, tx, signal.Event{
			SignalID:       state.id,
			Kind:           signal.EventFailure,
			Reason:         failure.reason,
			At:             now,
			FailureMessage: failure.message,
		})
	}

	// Arm a previously waiting signal to satisfy the persisted lifecycle constraint.
	_, err := tx.Exec(ctx, `
UPDATE signal_state
SET alerting = true,
    missing_since = $3,
    last_failure_at = $3,
    failure_reason = $4,
    armed_at = CASE
        WHEN last_ping IS NULL THEN coalesce(armed_at, $2)
        ELSE armed_at
    END
WHERE id = $1
`, state.id, now, failure.at, failure.reason)
	if err != nil {
		return err
	}

	if err := recordEvent(ctx, tx, signal.Event{
		SignalID:       state.id,
		Kind:           signal.EventFailure,
		Reason:         failure.reason,
		At:             now,
		FailureMessage: failure.message,
	}); err != nil {
		return err
	}
	return recordEvent(ctx, tx, signal.Event{
		SignalID:       state.id,
		Kind:           signal.EventMissing,
		Reason:         failure.reason,
		At:             failure.at,
		FailureMessage: failure.message,
	})
}

// signalExpected calculates the next expected ping timestamp in SQL.
const signalExpected = `
CASE
    WHEN cron <> '' THEN cron_due
    ELSE coalesce(schedule_anchor, last_ping, armed_at) + (expected_every_ns::float8 / 1000) * interval '1 microsecond'
END
`
