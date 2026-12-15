package postgres

import (
	"context"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ordinaryDeadlineSQL reads fresh schedule snapshots after acquiring the canonical signal locks.
const ordinaryDeadlineSQL = `
SELECT id, alerting, grace_period_ns, (` + signalExpected + `)
FROM signals JOIN signal_state USING (id)
WHERE id = ANY($1::uuid[])
  AND pause_mode = ''
  AND NOT EXISTS (
      SELECT 1 FROM signal_runs r
      WHERE r.signal_id = signals.id AND r.outcome = 'running'
  )
ORDER BY id
`

// scheduleBreachReason describes a missed expected ping after its grace period.
const scheduleBreachReason = "Ping deadline exceeded"

// missingDeadlinesSQL persists ordinary outages, complete event snapshots and eligible deliveries together.
const missingDeadlinesSQL = `
WITH changed AS (
    UPDATE signal_state AS s
    SET alerting = true,
        missing_since = breach.occurred_at,
        last_failure_at = breach.occurred_at,
        failure_reason = $3
    FROM unnest($1::uuid[], $2::timestamptz[]) AS breach(id, occurred_at)
    WHERE s.id = breach.id
    RETURNING s.id, s.missing_since, s.last_ping, s.schedule_anchor, s.armed_at, s.cron_due
), events AS (
    INSERT INTO signal_events (
        signal_id, kind, occurred_at, reason,
        schedule_every_ns, schedule_grace_ns, schedule_cron, schedule_timezone,
        last_ping_at, next_expected_at
    )
    SELECT changed.id, 'missing', missing_since, $3,
           expected_every_ns, grace_period_ns, cron, timezone,
           last_ping, (` + signalExpected + `)
    FROM changed JOIN signals USING (id)
    ORDER BY changed.id
    RETURNING id, signal_id
)
INSERT INTO deliveries (event_id, receiver_id)
SELECT events.id, sr.receiver_id
FROM events
JOIN signal_receivers sr ON sr.signal_id = events.signal_id
JOIN receivers r ON r.id = sr.receiver_id
WHERE sr.enabled AND NOT r.skip_missing
ORDER BY events.id, sr.receiver_id
`

// ordinaryDeadlineBatch separates simple schedule checks from execution and pause handling.
type ordinaryDeadlineBatch struct {
	// handled contains signals that do not require the individual deadline path.
	handled map[pgtype.UUID]struct{}
	// missingIDs identifies ordinary signals with an elapsed exact deadline.
	missingIDs pgtype.FlatArray[pgtype.UUID]
	// missingAt contains the corresponding end-of-grace timestamps.
	missingAt []time.Time
}

// readOrdinaryDeadlines classifies locked signals using the same deadline arithmetic as individual reports.
func readOrdinaryDeadlines(ctx context.Context, tx pgx.Tx, ids pgtype.FlatArray[pgtype.UUID]) (ordinaryDeadlineBatch, error) {
	batch := ordinaryDeadlineBatch{
		handled:    make(map[pgtype.UUID]struct{}, len(ids)),
		missingIDs: make(pgtype.FlatArray[pgtype.UUID], 0, len(ids)),
		missingAt:  make([]time.Time, 0, len(ids)),
	}
	rows, err := tx.Query(ctx, ordinaryDeadlineSQL, ids)
	if err != nil {
		return batch, err
	}
	defer rows.Close()

	// Evaluate one fresh instant for the ordinary candidates, not the pre-lock selection cutoff.
	now := time.Now().Truncate(time.Microsecond)
	for rows.Next() {
		var id pgtype.UUID
		var alerting bool
		var schedule signal.Schedule
		var due *time.Time
		if err := rows.Scan(&id, &alerting, (*int64)(&schedule.GracePeriod), &due); err != nil {
			return batch, err
		}
		batch.handled[id] = struct{}{}
		if shouldRecordMissingOnPing(alerting, schedule, due, now) {
			batch.missingIDs = append(batch.missingIDs, id)
			batch.missingAt = append(batch.missingAt, due.Add(schedule.GracePeriod))
		}
	}
	return batch, rows.Err()
}

// processOrdinaryDeadlines applies eligible schedule breaches without per-signal database round trips.
func processOrdinaryDeadlines(ctx context.Context, tx pgx.Tx, ids pgtype.FlatArray[pgtype.UUID]) (map[pgtype.UUID]struct{}, error) {
	batch, err := readOrdinaryDeadlines(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	if len(batch.missingIDs) == 0 {
		return batch.handled, nil
	}
	if _, err := tx.Exec(ctx, missingDeadlinesSQL, batch.missingIDs, batch.missingAt, scheduleBreachReason); err != nil {
		return nil, err
	}
	return batch.handled, nil
}
