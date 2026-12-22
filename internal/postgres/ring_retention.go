package postgres

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/containeroo/echo/internal/maintenance"
	"github.com/jackc/pgx/v5"
)

// configurePingCapacity serializes layout changes with writers across all replicas.
func (s *Store) configurePingCapacity(ctx context.Context) error {
	limit := s.maintenancePolicy.PingHistoryLimit
	var started time.Time
	var previous int
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT ping_capacity FROM maintenance_status WHERE singleton FOR UPDATE").Scan(&previous); err != nil {
			return err
		}
		if previous == limit {
			return nil
		}

		started = time.Now()
		s.logger.InfoContext(ctx, "resizing ping history", "previous_limit", previous, "new_limit", limit)
		return resizePingHistory(ctx, tx, limit)
	})
	if started.IsZero() {
		return err
	}

	log := s.logger.With("previous_limit", previous, "new_limit", limit, "duration", time.Since(started))
	if err != nil {
		log.ErrorContext(ctx, "ping history resize failed", "error", err)
		return err
	}
	log.InfoContext(ctx, "resized ping history")
	return nil
}

// resizePingHistory changes the slot layout and resets the expiry cursor atomically.
func resizePingHistory(ctx context.Context, tx pgx.Tx, limit int) error {
	if _, err := tx.Exec(ctx, "LOCK TABLE signal_state, signal_pings IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, resizeRingSQL, limit); err != nil {
		return err
	}

	_, err := tx.Exec(ctx, `
UPDATE maintenance_status
SET ping_capacity = $1, ping_age_signal = NULL, ping_age_slot = NULL
WHERE singleton
`, limit)
	return err
}

// resizeRingSQL retains the newest suffix and redistributes it across the new slots.
var resizeRingSQL = fmt.Sprintf(`
WITH removed AS (
    DELETE FROM signal_pings RETURNING signal_id, timestamps, event_ids
), ranked AS (
    SELECT p.signal_id, item.at, item.id, s.ping_sequence,
           row_number() OVER (PARTITION BY p.signal_id ORDER BY item.at DESC, item.id DESC) AS age
    FROM removed p
    JOIN signal_state s ON s.id = p.signal_id
    CROSS JOIN LATERAL unnest(p.timestamps, p.event_ids) item(at, id)
), retained AS (
    SELECT *, ping_sequence - age + 1 AS n
    FROM ranked WHERE $1::bigint = 0 OR age <= $1
)
INSERT INTO signal_pings (signal_id, slot, sequence, timestamps, event_ids)
SELECT signal_id, mod(n - 1, coalesce(nullif($1, 0), %d)) / %d,
       max(n), array_agg(at ORDER BY n), array_agg(id ORDER BY n)
FROM retained GROUP BY 1, 2
`, math.MaxInt64, pingChunkSize)

// expireRingStep trims expired prefixes and removes empty slots in bounded transactions.
func (s *Store) expireRingStep(ctx context.Context, conn *pgx.Conn, cutoff time.Time) retentionStep {
	return func() (bool, error) {
		started := time.Now()
		var deleted int64
		var more bool
		err := conn.QueryRow(ctx, expireRingSQL, cutoff, retentionBatchSize).Scan(&deleted, &more)
		s.observeRetentionBatch(maintenance.Pings, started, deleted, err)
		return more, err
	}
}

// expireRingSQL bounds both the index walk and the number of locked chunks.
// Save the last examined key with the deletions so a restart resumes the sweep.
const expireRingSQL = `
WITH cursor_key AS MATERIALIZED (
    SELECT coalesce(ping_age_signal, '00000000-0000-0000-0000-000000000000') AS id,
           coalesce(ping_age_slot, -1) AS slot
    FROM maintenance_status WHERE singleton FOR UPDATE
), page AS MATERIALIZED (
    SELECT signal_id, slot FROM signal_pings
    WHERE (signal_id, slot) > (SELECT id, slot FROM cursor_key)
    ORDER BY signal_id, slot LIMIT 16000
), boundary AS (
    SELECT signal_id, slot FROM page ORDER BY signal_id DESC, slot DESC LIMIT 1
), expired AS MATERIALIZED (
    SELECT signal_id, slot, cardinality(timestamps) AS size,
           (SELECT count(*)::integer FROM unnest(timestamps) stamp WHERE stamp < $1) AS n
    FROM signal_pings
    WHERE (signal_id, slot) > (SELECT id, slot FROM cursor_key)
      AND (signal_id, slot) <= (SELECT signal_id, slot FROM boundary)
      AND timestamps[1] < $1
    ORDER BY signal_id, slot LIMIT $2 FOR UPDATE SKIP LOCKED
), removed AS (
    DELETE FROM signal_pings p USING expired e
    WHERE (p.signal_id,p.slot) = (e.signal_id,e.slot) AND e.n = e.size
), trimmed AS (
    UPDATE signal_pings p
    SET timestamps = p.timestamps[e.n+1:], event_ids = p.event_ids[e.n+1:]
    FROM expired e WHERE (p.signal_id,p.slot) = (e.signal_id,e.slot) AND e.n < e.size
), progress AS (
    SELECT coalesce(sum(n), 0) AS deleted, count(*) = $2 AS full_batch FROM expired
), next_key AS (
    SELECT signal_id, slot FROM expired WHERE (SELECT full_batch FROM progress)
    UNION ALL
    SELECT signal_id, slot FROM boundary WHERE NOT (SELECT full_batch FROM progress)
    ORDER BY signal_id DESC, slot DESC LIMIT 1
)
UPDATE maintenance_status m
SET deleted_events = m.deleted_events + p.deleted,
    ping_age_signal = k.signal_id, ping_age_slot = k.slot
FROM progress p LEFT JOIN next_key k ON true
WHERE m.singleton
RETURNING p.deleted, k.signal_id IS NOT NULL
`
