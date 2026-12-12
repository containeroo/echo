package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// retentionBatchSize limits the number of primary records changed in one pruning transaction.
const retentionBatchSize = 1000

// pingRetentionSignalsPerBatch bounds each scan of signal retention boundaries.
const pingRetentionSignalsPerBatch = 100

// pruneRunsSQL deletes completed executions in chronological batches, never active runs.
const pruneRunsSQL = `
WITH candidates AS (
    SELECT id FROM signal_runs
    WHERE finished_at < $1 AND finished_at >= coalesce($3::timestamptz, '-infinity')
      AND (finished_at, id) > (coalesce($3::timestamptz, '-infinity'), $4::bigint)
    ORDER BY finished_at, id LIMIT $2 FOR UPDATE
), removed AS (
    DELETE FROM signal_runs r USING candidates c WHERE r.id = c.id
    RETURNING r.finished_at AS at, r.id
)
`

// prunePausesSQL deletes only closed pause intervals outside the retained window.
const prunePausesSQL = `
WITH candidates AS (
    SELECT id FROM signal_pauses
    WHERE ended_at < $1 AND ended_at >= coalesce($3::timestamptz, '-infinity')
      AND (ended_at, id) > (coalesce($3::timestamptz, '-infinity'), $4::bigint)
    ORDER BY ended_at, id LIMIT $2 FOR UPDATE
), removed AS (
    DELETE FROM signal_pauses p USING candidates c WHERE p.id = c.id
    RETURNING p.ended_at AS at, p.id
)
`

// pruneDeliveriesSQL removes expired terminal delivery records and their dependent attempts.
const pruneDeliveriesSQL = `
WITH candidates AS (
    SELECT id FROM notification_deliveries
    WHERE finished_at < $1 AND status IN ('delivered', 'exhausted', 'cancelled')
      AND finished_at >= coalesce($3::timestamptz, '-infinity')
      AND (finished_at, id) > (coalesce($3::timestamptz, '-infinity'), $4::bigint)
    ORDER BY finished_at, id LIMIT $2 FOR UPDATE
), removed AS (
    DELETE FROM notification_deliveries d USING candidates c WHERE d.id = c.id
    RETURNING d.finished_at AS at, d.id
)
`

// pruneEventsSQL preserves every event referenced by retained delivery history or pending work.
const pruneEventsSQL = `
WITH candidates AS (
    SELECT e.id FROM signal_events e
    WHERE e.occurred_at < $1 AND e.occurred_at >= coalesce($3::timestamptz, '-infinity')
      AND (e.occurred_at, e.id) > (coalesce($3::timestamptz, '-infinity'), $4::bigint)
      AND NOT EXISTS (SELECT 1 FROM notification_deliveries d WHERE d.event_id = e.id)
      AND NOT EXISTS (SELECT 1 FROM deliveries d WHERE d.event_id = e.id)
    ORDER BY e.occurred_at, e.id LIMIT $2 FOR UPDATE OF e
), removed AS (
    DELETE FROM signal_events e USING candidates c WHERE e.id = c.id
    RETURNING e.occurred_at AS at, e.id
)
`

// pruneBatchResultSQL returns the count and last key from a bounded delete without transferring every row.
const pruneBatchResultSQL = `
SELECT count(*) OVER (), at, id FROM removed ORDER BY at DESC, id DESC LIMIT 1
`

// countPrunedEventsSQL records committed event deletion progress.
const countPrunedEventsSQL = `
UPDATE maintenance_status
SET deleted_events = deleted_events + $1
WHERE singleton
`

// countPrunedDeliveriesSQL records committed terminal delivery deletion progress.
const countPrunedDeliveriesSQL = `
UPDATE maintenance_status
SET deleted_deliveries = deleted_deliveries + $1
WHERE singleton
`

// retentionCursor advances through the existing time indexes without rescanning older deleted rows.
type retentionCursor struct {
	// at is nil before the first batch.
	at *time.Time
	// id breaks timestamp ties between retained history rows.
	id int64
}

// pruneHistory advances availability coverage before pruning history in independently committed batches.
func (s *Store) pruneHistory(ctx context.Context, conn *pgx.Conn, now time.Time) error {
	cutoff := now.Add(-s.maintenancePolicy.HistoryRetention)
	if err := advanceHistoryCoverage(ctx, conn, cutoff); err != nil {
		return err
	}
	if err := pruneHistoryBatches(ctx, conn, cutoff, pruneRunsSQL, ""); err != nil {
		return err
	}
	if err := pruneHistoryBatches(ctx, conn, cutoff, prunePausesSQL, ""); err != nil {
		return err
	}
	if err := pruneHistoryBatches(ctx, conn, now.Add(-s.maintenancePolicy.NotificationRetention), pruneDeliveriesSQL, countPrunedDeliveriesSQL); err != nil {
		return err
	}
	if err := pruneHistoryBatches(ctx, conn, cutoff, pruneEventsSQL, countPrunedEventsSQL); err != nil {
		return err
	}
	if s.maintenancePolicy.PingHistoryLimit > 0 {
		if err := prunePingHistory(ctx, conn, s.maintenancePolicy.PingHistoryLimit); err != nil {
			return err
		}
	}
	return pruneSessions(ctx, conn, now.UnixNano())
}

// prunePingHistory advances through signals and commits bounded deletions independently.
func prunePingHistory(ctx context.Context, conn *pgx.Conn, limit int) error {
	var after string
	for {
		var count int64
		var next *string
		err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, `
WITH page AS MATERIALIZED (
    SELECT id FROM signals WHERE id > $1 ORDER BY id LIMIT $2
), boundaries AS MATERIALIZED (
    SELECT p.id, boundary.occurred_at, boundary.event_id
    FROM page p
    CROSS JOIN LATERAL (
        SELECT occurred_at, id AS event_id FROM signal_events
        WHERE signal_id = p.id AND kind = 'ping'
        ORDER BY occurred_at DESC, id DESC OFFSET $3 - 1 LIMIT 1
    ) boundary
), candidates AS MATERIALIZED (
    SELECT e.id FROM boundaries b
    JOIN signal_events e ON e.signal_id = b.id AND e.kind = 'ping'
      AND (e.occurred_at, e.id) < (b.occurred_at, b.event_id)
    WHERE NOT EXISTS (SELECT 1 FROM notification_deliveries n WHERE n.event_id = e.id)
      AND NOT EXISTS (SELECT 1 FROM deliveries d WHERE d.event_id = e.id)
      AND NOT EXISTS (
          SELECT 1 FROM deliveries d JOIN signal_events pending ON pending.id = d.event_id
          WHERE pending.signal_id = e.signal_id AND pending.schedule_every_ns IS NULL
            AND pending.occurred_at >= e.occurred_at
      )
    ORDER BY e.occurred_at, e.id LIMIT $4 FOR UPDATE OF e
), removed AS (
    DELETE FROM signal_events e USING candidates c WHERE e.id = c.id RETURNING e.id
)
SELECT (SELECT count(*) FROM removed), (SELECT max(id) FROM page)
`, after, pingRetentionSignalsPerBatch, limit, retentionBatchSize).Scan(&count, &next); err != nil {
				return err
			}
			if count > 0 {
				_, err := tx.Exec(ctx, countPrunedEventsSQL, count)
				return err
			}
			return nil
		})
		if err != nil {
			return err
		}
		if next == nil {
			return nil
		}
		if count == 0 {
			after = *next
		}
	}
}

// advanceHistoryCoverage commits the conservative availability boundary before removing any evidence.
func advanceHistoryCoverage(ctx context.Context, conn *pgx.Conn, cutoff time.Time) error {
	var after string
	for {
		var next *string
		err := conn.QueryRow(ctx, `
WITH candidates AS (
    SELECT id FROM signals WHERE id > $2 AND history_since < $1
    ORDER BY id LIMIT $3 FOR UPDATE
), updated AS (
    UPDATE signals s SET history_since = $1 FROM candidates c WHERE s.id = c.id
    RETURNING s.id
)
SELECT max(id) FROM updated
`, cutoff, after, retentionBatchSize).Scan(&next)
		if err != nil {
			return err
		}
		if next == nil {
			return nil
		}
		after = *next
	}
}

// pruneHistoryBatches advances a chronological cursor until all eligible rows in this pass are removed.
func pruneHistoryBatches(ctx context.Context, conn *pgx.Conn, cutoff time.Time, query, counter string) error {
	var cursor retentionCursor
	for {
		count, next, err := pruneHistoryBatch(ctx, conn, cutoff, query, counter, cursor)
		if err != nil {
			return err
		}
		if count == 0 {
			return nil
		}
		cursor = next
	}
}

// pruneHistoryBatch commits deletions and their maintenance counter together before advancing the cursor.
func pruneHistoryBatch(ctx context.Context, conn *pgx.Conn, cutoff time.Time, query, counter string, cursor retentionCursor) (int64, retentionCursor, error) {
	var count int64
	var next retentionCursor
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, query+pruneBatchResultSQL, cutoff, retentionBatchSize, cursor.at, cursor.id).Scan(&count, &next.at, &next.id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if counter == "" {
			return nil
		}
		_, err = tx.Exec(ctx, counter, count)
		return err
	})
	if err != nil {
		return 0, cursor, err
	}
	return count, next, nil
}

// pruneSessions removes expired sessions and records committed progress in bounded transactions.
func pruneSessions(ctx context.Context, conn *pgx.Conn, cutoff int64) error {
	for {
		var count int64
		err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `
WITH candidates AS (
    SELECT token_hash FROM sessions WHERE expires_at <= $1
    ORDER BY expires_at, token_hash LIMIT $2 FOR UPDATE
)
DELETE FROM sessions s USING candidates c WHERE s.token_hash = c.token_hash
`, cutoff, retentionBatchSize)
			if err != nil {
				return err
			}
			count = tag.RowsAffected()
			if count == 0 {
				return nil
			}
			_, err = tx.Exec(ctx, `
UPDATE maintenance_status
SET deleted_sessions = deleted_sessions + $1
WHERE singleton
`, count)
			return err
		})
		if err != nil {
			return err
		}
		if count == 0 {
			return nil
		}
	}
}
