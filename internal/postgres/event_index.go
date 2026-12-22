package postgres

import (
	"context"
	"time"

	"github.com/containeroo/echo/internal/maintenance"
	"github.com/jackc/pgx/v5"
)

// eventIDWindow bounds the primary key range examined even when few events qualify.
const eventIDWindow = 32 * retentionBatchSize

// expiredEventBoundsSQL lets BRIN narrow the heap scan once per pass. Counting also
// avoids separate min/max primary key walks through potentially millions of recent rows.
const expiredEventBoundsSQL = `
SELECT min(id), max(id), count(*)
FROM signal_events
WHERE occurred_at < $1
`

// pruneEventWindowSQL skips identity gaps and locks only eligible events in ID order.
const pruneEventWindowSQL = `
WITH candidates AS (
    SELECT e.id
    FROM signal_events e
    WHERE e.id BETWEEN $1 AND $2
      AND e.occurred_at < $3
      AND NOT EXISTS (SELECT 1 FROM notification_deliveries d WHERE d.event_id = e.id)
      AND NOT EXISTS (SELECT 1 FROM deliveries d WHERE d.event_id = e.id)
    ORDER BY e.id
    LIMIT $4
    FOR UPDATE OF e SKIP LOCKED
), removed AS (
    DELETE FROM signal_events e USING candidates c WHERE e.id = c.id
    RETURNING e.id, e.kind
)
SELECT count(*), count(*) FILTER (WHERE kind = 'ping'), max(id)
FROM removed
`

// brinEventStep scans a fixed expired ID span for the experimental benchmark index.
// Each pass rediscovers skipped locks, released references and late backdated inserts.
func (s *Store) brinEventStep(ctx context.Context, conn *pgx.Conn, cutoff time.Time) retentionStep {
	var first, last *int64
	return func() (bool, error) {
		started := time.Now()
		if first == nil {
			var expired int64
			err := conn.QueryRow(ctx, expiredEventBoundsSQL, cutoff).Scan(&first, &last, &expired)
			if err != nil || expired == 0 {
				s.observeRetentionBatch(maintenance.Events, started, 0, err)
				return false, err
			}
		}

		count, next, err := pruneEventWindow(ctx, conn, cutoff, *first, *last)
		s.observeRetentionBatch(maintenance.Events, started, count, err)
		if err != nil {
			return false, err
		}
		first = next
		return first != nil, nil
	}
}

// pruneEventWindow advances past a sparse window even when it deleted no rows.
func pruneEventWindow(ctx context.Context, conn *pgx.Conn, cutoff time.Time, first, last int64) (int64, *int64, error) {
	end := last
	if last-first >= eventIDWindow {
		end = first + eventIDWindow - 1
	}

	var count, pings int64
	var next *int64
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		var removed *int64
		err := tx.QueryRow(ctx, pruneEventWindowSQL, first, end, cutoff, retentionBatchSize).Scan(&count, &pings, &removed)
		if err != nil {
			return err
		}
		if count > 0 {
			if err := recordPrunedHistory(ctx, tx, countPrunedEventsSQL, count, pings); err != nil {
				return err
			}
		}

		if count == retentionBatchSize && *removed < end {
			next = new(*removed + 1)
			return nil
		}
		if end == last {
			return nil
		}
		return tx.QueryRow(ctx, `
SELECT min(id) FROM signal_events WHERE id > $1 AND id <= $2
`, end, last).Scan(&next)
	})
	if err != nil {
		return 0, nil, err
	}
	return count, next, nil
}
