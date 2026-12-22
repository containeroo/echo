package postgres

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/containeroo/echo/internal/maintenance"
	"github.com/jackc/pgx/v5"
)

// InitializeMaintenance commits the ring layout and cleanup schedule before HTTP startup.
func (s *Store) InitializeMaintenance(ctx context.Context) error {
	limit := s.maintenancePolicy.PingHistoryLimit
	revision := s.maintenancePolicy.PingHistoryRevision

	var started time.Time
	var previous int
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var err error
		previous, err = lockPingPolicy(ctx, tx, revision, limit)
		if err != nil {
			return err
		}

		if previous != limit {
			started = time.Now()
			s.logger.InfoContext(ctx, "resizing ping history", "previous_limit", previous, "new_limit", limit, "revision", revision)
			if err := resizePingHistory(ctx, tx, limit); err != nil {
				return err
			}
		}

		if err := savePingPolicy(ctx, tx, revision, limit); err != nil {
			return err
		}

		return s.initializeSchedule(ctx, tx)
	})

	if started.IsZero() {
		return err
	}

	log := s.logger.With(
		"previous_limit", previous,
		"new_limit", limit,
		"revision", revision,
		"duration", time.Since(started),
	)

	if err != nil {
		log.ErrorContext(ctx, "ping history resize failed", "error", err)
		return err
	}

	log.InfoContext(ctx, "resized ping history")

	return nil
}

// lockPingPolicy waits for any active pass before checking the requested revision.
func lockPingPolicy(ctx context.Context, tx pgx.Tx, revision, limit int) (int, error) {
	if _, err := tx.Exec(ctx, `
SELECT pg_advisory_xact_lock($1::int, 'maintenance_status'::regclass::oid::int)
`, workerLockNamespace); err != nil {
		return 0, err
	}

	var current *int
	var previous int
	err := tx.QueryRow(ctx, `
SELECT ping_capacity, ping_revision FROM maintenance_status WHERE singleton FOR UPDATE
`).Scan(&previous, &current)
	if err != nil {
		return 0, err
	}

	// A NULL revision marks the first startup after migration 015.
	if current == nil || revision > *current || (revision == *current && previous == limit) {
		return previous, nil
	}

	return 0, fmt.Errorf("ping history revision %d (limit %d) conflicts with database revision %d (limit %d): "+
		"use the current settings or increase --ping-history-revision", revision, limit, *current, previous)
}

// savePingPolicy resets age cleanup only when the slot layout changes.
func savePingPolicy(ctx context.Context, tx pgx.Tx, revision, limit int) error {
	_, err := tx.Exec(ctx, `
UPDATE maintenance_status
SET ping_revision = $1, ping_capacity = $2,
    ping_age_signal = CASE WHEN ping_capacity = $2 THEN ping_age_signal END,
    ping_age_slot = CASE WHEN ping_capacity = $2 THEN ping_age_slot END
WHERE singleton AND ping_revision IS DISTINCT FROM $1
`, revision, limit)
	return err
}

// resizePingHistory blocks writers until all retained entries use the new layout.
func resizePingHistory(ctx context.Context, tx pgx.Tx, limit int) error {
	if _, err := tx.Exec(ctx, "LOCK TABLE signal_state, signal_pings IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return err
	}

	_, err := tx.Exec(ctx, resizeRingSQL, limit)
	return err
}

// resizeRingSQL ranks entries from the current sequence head to preserve the next write position.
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

// expireRingSQL saves the scan position in the same transaction as the deletions.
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
    -- A full delete batch may stop partway through the page. Resume at the last expired slot.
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
