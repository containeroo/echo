package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
)

// recordEvent persists a signal event and enqueues notifications for missing and restored transitions.
func recordEvent(ctx context.Context, tx pgx.Tx, id string, kind signal.EventKind, reason string, now time.Time, outageStart *time.Time) error {
	var event int64
	err := tx.QueryRow(ctx, `
INSERT INTO signal_events (signal_id, kind, occurred_at, reason, outage_start)
VALUES ($1, $2, $3, $4, $5)
RETURNING id
`, id, kind, now, reason, outageStart).Scan(&event)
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
  AND (($3 = 'missing' AND NOT r.skip_missing)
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

// reportSignal serializes authenticated success and failure reports with deadline processing.
func (s *Store) reportSignal(ctx context.Context, address, token string, failed bool) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var id string
		var alerting bool
		var schedule signal.Schedule
		var due, missingSince *time.Time
		var digest []byte
		err := tx.QueryRow(ctx, `
SELECT
    id,
    alerting,
    expected_every_ns,
    grace_period_ns,
    cron,
    timezone,
    ping_token_hash,
    missing_since,
`+signalExpected+`
FROM signals
WHERE id = $1 OR ping_alias = $1
FOR UPDATE
`, address).Scan(
			&id,
			&alerting,
			(*int64)(&schedule.ExpectedEvery),
			(*int64)(&schedule.GracePeriod),
			&schedule.Cron,
			&schedule.Timezone,
			&digest,
			&missingSince,
			&due,
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return signal.ErrUnknown
		}

		if err != nil {
			return err
		}

		if !security.Matches(digest, token) {
			return signal.ErrUnauthorized
		}

		now := time.Now() // sample time after acquiring the signal lock, not before waiting for it
		if failed {
			return reportFailure(ctx, tx, id, alerting, schedule, due, now)
		}
		return reportSuccess(ctx, tx, id, alerting, schedule, due, now, missingSince)
	})
}

// reportFailure records an explicit failure at the earliest known missed deadline.
func reportFailure(ctx context.Context, tx pgx.Tx, id string, alerting bool, schedule signal.Schedule, due *time.Time, now time.Time) error {
	if shouldRecordMissingOnPing(alerting, schedule, due, now) {
		return failSignal(ctx, tx, id, alerting, now, due.Add(schedule.GracePeriod), "Ping deadline exceeded")
	}
	return failSignal(ctx, tx, id, alerting, now, now, "Explicit failure report")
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
    cron_due = $3,
    alerting = false,
    missing_since = NULL
WHERE id = $1
`, id, now, nextDue)
	if err != nil {
		return err
	}

	if alerting {
		return recordEvent(ctx, tx, id, signal.EventRestored, "Successful ping", now, missingSince)
	}

	return recordEvent(ctx, tx, id, signal.EventPing, "", now, nil)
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
	if alerting {
		return recordEvent(ctx, tx, id, signal.EventFailure, "Explicit failure report", now, nil)
	}

	// Arm a previously waiting signal to satisfy the persisted lifecycle constraint.
	_, err := tx.Exec(ctx, `
UPDATE signals
SET alerting = true,
    missing_since = $3,
    armed_at = CASE
        WHEN last_ping IS NULL THEN coalesce(armed_at, $2)
        ELSE armed_at
    END
WHERE id = $1
`, id, now, missingAt)
	if err != nil {
		return err
	}

	if err := recordEvent(ctx, tx, id, signal.EventFailure, "Explicit failure report", now, nil); err != nil {
		return err
	}
	return recordEvent(ctx, tx, id, signal.EventMissing, reason, missingAt, nil)
}

// MarkMissing persists missing transitions and their pending deliveries.
func (s *Store) MarkMissing(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		now := time.Now()
		rows, err := tx.Query(ctx, `
UPDATE signals
SET alerting = true,
    missing_since = `+signalDeadline+`
WHERE NOT alerting
AND
`+signalDeadline+`
<= $1
RETURNING id, missing_since
`, now)
		if err != nil {
			return err
		}

		// Consume the UPDATE result before issuing further commands on the same transaction connection.
		transitions, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (missingTransition, error) {
			var transition missingTransition
			err := row.Scan(&transition.id, &transition.at)
			return transition, err
		})
		if err != nil {
			return err
		}

		for _, transition := range transitions {
			if err := recordEvent(ctx, tx, transition.id, signal.EventMissing, "Ping deadline exceeded", transition.at, nil); err != nil {
				return err
			}
		}

		return nil
	})
}

// missingTransition describes a newly committed deadline breach.
type missingTransition struct {
	// id identifies the signal.
	id string
	// at is the grace-period deadline.
	at time.Time
}

// signalExpected calculates the next expected ping timestamp in SQL.
const signalExpected = `
CASE
    WHEN cron <> '' THEN cron_due
    ELSE coalesce(last_ping, armed_at) + (expected_every_ns::float8 / 1000) * interval '1 microsecond'
END
`

// signalDeadline extends the expected ping timestamp by its grace period.
const signalDeadline = signalExpected + `
+ (grace_period_ns::float8 / 1000) * interval '1 microsecond'
`

// NextSignalDeadline excludes signals waiting for their first ping or already alerting.
func (s *Store) NextSignalDeadline(ctx context.Context) (time.Time, error) {
	return s.nextDeadline(ctx, `
SELECT min(
`+signalDeadline+`
)
FROM signals
WHERE NOT alerting
`)
}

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
