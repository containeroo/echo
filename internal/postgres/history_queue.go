package postgres

import (
	"context"

	"github.com/containeroo/echo/internal/maintenance"
	"github.com/jackc/pgx/v5"
)

// pruneQueued locks requests before taking a fresh snapshot of their history.
// Concurrent writers enqueue again after the transaction releases its locks.
func pruneQueued(ctx context.Context, conn *pgx.Conn, category maintenance.Category, limit, batch int, query string) (int64, bool, error) {
	var count int64
	var more bool
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
SELECT signal_id::text FROM history_queue
WHERE category = $1 ORDER BY queued_at, signal_id
LIMIT $2 FOR UPDATE SKIP LOCKED
`, string(category), retentionSignalsPerBatch)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil || len(ids) == 0 {
			return err
		}
		if limit > 0 {
			if err := tx.QueryRow(ctx, query, ids, limit, batch).Scan(&count); err != nil {
				return err
			}
		}
		more = len(ids) == retentionSignalsPerBatch || count == int64(batch)
		if count == int64(batch) {
			return nil
		}
		_, err = tx.Exec(ctx, `
DELETE FROM history_queue WHERE category = $1 AND signal_id = ANY(($2::text[])::uuid[])
`, string(category), ids)
		return err
	})
	if err != nil {
		return 0, true, err
	}
	return count, more, nil
}

// reconcileStep recovers missed requests in bounded pages after upgrades and policy changes.
func reconcileStep(ctx context.Context, conn *pgx.Conn) retentionStep {
	return func() (bool, error) {
		var more bool
		err := conn.QueryRow(ctx, `
WITH page AS MATERIALIZED (
    SELECT id FROM signals
    WHERE id >= coalesce((SELECT reconcile_cursor FROM maintenance_status WHERE singleton),
                         '00000000-0000-0000-0000-000000000000'::uuid)
      AND id IS DISTINCT FROM (SELECT reconcile_cursor FROM maintenance_status WHERE singleton)
    ORDER BY id LIMIT $1
), queued AS (
    INSERT INTO history_queue(category, signal_id)
    SELECT category, id FROM page CROSS JOIN
        (VALUES ('deliveries'), ('events'), ('runs'), ('pauses'), ('pings')) AS categories(category)
    WHERE CASE category
        WHEN 'events' THEN EXISTS (SELECT FROM signal_events e WHERE e.signal_id = page.id AND kind <> 'ping')
        WHEN 'pings' THEN EXISTS (SELECT FROM signal_events e WHERE e.signal_id = page.id AND kind = 'ping')
        WHEN 'runs' THEN EXISTS (SELECT FROM signal_runs r WHERE r.signal_id = page.id AND finished_at IS NOT NULL)
        WHEN 'deliveries' THEN EXISTS (SELECT FROM notification_deliveries d WHERE d.signal_id = page.id AND finished_at IS NOT NULL)
        WHEN 'pauses' THEN EXISTS (SELECT FROM signal_pauses a WHERE a.signal_id = page.id AND ended_at IS NOT NULL)
    END
    ON CONFLICT DO NOTHING
), progress AS (
    SELECT (SELECT id FROM page ORDER BY id DESC LIMIT 1) AS cursor_id
)
UPDATE maintenance_status SET reconcile_cursor = cursor_id,
    reconcile_after = CASE WHEN cursor_id IS NULL THEN now() + interval '24 hours' ELSE reconcile_after END,
    last_reconciliation = CASE WHEN cursor_id IS NULL THEN now() ELSE last_reconciliation END
FROM progress WHERE singleton
RETURNING cursor_id IS NOT NULL
`, retentionSignalsPerBatch).Scan(&more)
		return more, err
	}
}

// expireAvailabilityStep removes archived intervals outside the reporting window.
func expireAvailabilityStep(ctx context.Context, conn *pgx.Conn) retentionStep {
	return func() (bool, error) {
		tag, err := conn.Exec(ctx, `
DELETE FROM availability_archive WHERE ctid IN (
    SELECT ctid FROM availability_archive
    WHERE ended_at < (SELECT now() - availability_window FROM maintenance_status WHERE singleton)
    ORDER BY ended_at LIMIT $1
)
`, retentionBatchSize)
		return tag.RowsAffected() == retentionBatchSize, err
	}
}
