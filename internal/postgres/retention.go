package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/containeroo/echo/internal/maintenance"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// retentionBatchSize limits the number of primary records changed in one pruning transaction.
const retentionBatchSize = 1000

// pingRetentionBatchSize limits high-volume ordinary ping deletions independently of lifecycle history.
const pingRetentionBatchSize = 4000

// pingRetentionSignalsPerBatch bounds each scan of signal retention boundaries.
const pingRetentionSignalsPerBatch = 100

// pruneRunsSQL deletes completed executions in chronological batches, never active runs.
const pruneRunsSQL = `
WITH candidates AS (
    SELECT id FROM signal_runs
    WHERE finished_at < $1 AND finished_at >= coalesce($3::timestamptz, '-infinity')
      AND (finished_at, id) > (coalesce($3::timestamptz, '-infinity'), $4::bigint)
    ORDER BY finished_at, id LIMIT $2 FOR UPDATE SKIP LOCKED
), removed AS (
    DELETE FROM signal_runs r USING candidates c WHERE r.id = c.id
    RETURNING r.finished_at AS at, r.id, false AS ping
)
`

// prunePausesSQL deletes only closed pause intervals outside the retained window.
const prunePausesSQL = `
WITH candidates AS (
    SELECT id FROM signal_pauses
    WHERE ended_at < $1 AND ended_at >= coalesce($3::timestamptz, '-infinity')
      AND (ended_at, id) > (coalesce($3::timestamptz, '-infinity'), $4::bigint)
    ORDER BY ended_at, id LIMIT $2 FOR UPDATE SKIP LOCKED
), removed AS (
    DELETE FROM signal_pauses p USING candidates c WHERE p.id = c.id
    RETURNING p.ended_at AS at, p.id, false AS ping
)
`

// pruneDeliveriesSQL removes expired terminal delivery records and their dependent attempts.
const pruneDeliveriesSQL = `
WITH candidates AS (
    SELECT id FROM notification_deliveries
    WHERE finished_at < $1 AND status IN ('delivered', 'exhausted', 'cancelled')
      AND finished_at >= coalesce($3::timestamptz, '-infinity')
      AND (finished_at, id) > (coalesce($3::timestamptz, '-infinity'), $4::bigint)
    ORDER BY finished_at, id LIMIT $2 FOR UPDATE SKIP LOCKED
), removed AS (
    DELETE FROM notification_deliveries d USING candidates c WHERE d.id = c.id
    RETURNING d.finished_at AS at, d.id, false AS ping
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
    ORDER BY e.occurred_at, e.id LIMIT $2 FOR UPDATE OF e SKIP LOCKED
), removed AS (
    DELETE FROM signal_events e USING candidates c WHERE e.id = c.id
    RETURNING e.occurred_at AS at, e.id, e.kind = 'ping' AS ping
)
`

// pruneBatchResultSQL returns the count and last key from a bounded delete without transferring every row.
const pruneBatchResultSQL = `
SELECT count(*) OVER (), count(*) FILTER (WHERE ping) OVER (), at, id FROM removed ORDER BY at DESC, id DESC LIMIT 1
`

// countPrunedEventsSQL records committed event deletion progress.
const countPrunedEventsSQL = `
UPDATE maintenance_status
SET deleted_events = deleted_events + $1, pruned_ping_events = pruned_ping_events + $2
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

// retentionWorkBudget limits cooperative work before yielding to the next scheduled pass.
const retentionWorkBudget = 10 * time.Second

// retentionBatchDelay gives foreground traffic time between independently committed deletes.
const retentionBatchDelay = 2 * time.Millisecond

// retentionStep performs one bounded batch and reports whether its category has more work.
type retentionStep func() (bool, error)

// retentionResult reports pending work separately for the two maintenance schedules.
type retentionResult struct {
	// generalMore indicates unfinished age-based or session pruning.
	generalMore bool
	// pingMore indicates unfinished count retention.
	pingMore bool
	// pingDeleted records any committed count-retention deletions in this pass.
	pingDeleted bool
}

// retentionWork tracks categories that have not completed their bounded work.
type retentionWork struct {
	// remaining counts categories still requiring another turn or retry.
	remaining int
}

// track marks a category complete only after a successful final step.
func (w *retentionWork) track(step retentionStep) retentionStep {
	w.remaining++
	return func() (bool, error) {
		more, err := step()
		if !more && err == nil {
			w.remaining--
		}
		return more, err
	}
}

// pruneHistory shares a cooperative work budget between the independently due schedules.
func (s *Store) pruneHistory(ctx context.Context, conn *pgx.Conn, now time.Time, due maintenanceDue) (retentionResult, error) {
	var general, pings retentionWork
	var result retentionResult
	var steps []retentionStep
	if due.general {
		generalSteps, err := s.generalRetentionSteps(ctx, conn, now)
		if err != nil {
			return retentionResult{generalMore: true, pingMore: due.pings}, err
		}
		for _, step := range generalSteps {
			steps = append(steps, general.track(step))
		}
	}
	if due.pings {
		steps = append(steps, pings.track(s.pingHistoryStep(ctx, conn, s.maintenancePolicy.PingHistoryLimit, &result.pingDeleted)))
	}
	err := runRetentionSteps(ctx, steps, now.Add(retentionWorkBudget))
	result.generalMore = general.remaining > 0
	result.pingMore = pings.remaining > 0
	return result, err
}

// generalRetentionSteps advances availability coverage and prepares age-based cleanup.
func (s *Store) generalRetentionSteps(ctx context.Context, conn *pgx.Conn, now time.Time) ([]retentionStep, error) {
	cutoff := now.Add(-s.maintenancePolicy.HistoryRetention)
	// A global monotonic floor avoids updating and locking every signal on each pass.
	var brin bool
	if err := conn.QueryRow(ctx, `
UPDATE maintenance_status
SET history_floor = greatest(history_floor, $1)
WHERE singleton
RETURNING to_regclass('signal_events_retention') IS NULL
      AND to_regclass('signal_events_retention_brin') IS NOT NULL
`, cutoff).Scan(&brin); err != nil {
		return nil, err
	}
	events := s.historyStep(ctx, conn, cutoff, pruneEventsSQL, countPrunedEventsSQL, maintenance.Events)
	if brin {
		events = s.brinEventStep(ctx, conn, cutoff)
	}

	return []retentionStep{
		s.historyStep(ctx, conn, now.Add(-s.maintenancePolicy.NotificationRetention), pruneDeliveriesSQL, countPrunedDeliveriesSQL, maintenance.Deliveries),
		events,
		s.historyStep(ctx, conn, cutoff, pruneRunsSQL, "", maintenance.Runs),
		s.historyStep(ctx, conn, cutoff, prunePausesSQL, "", maintenance.Pauses),
		s.sessionHistoryStep(ctx, conn, now.UnixNano()),
	}, nil
}

// runRetentionSteps yields between batches and gives every category a turn before repeating.
func runRetentionSteps(ctx context.Context, steps []retentionStep, deadline time.Time) error {
	// Even when the first round exceeds the budget, every category gets one turn.
	firstRound := len(steps)
	var failures error
	for len(steps) > 0 {
		if err := ctx.Err(); err != nil {
			return errors.Join(failures, err)
		}
		if firstRound <= 0 && time.Now().After(deadline) {
			return failures
		}
		step := steps[0]
		steps = steps[1:]
		firstRound--
		more, err := step()
		if err != nil {
			failures = errors.Join(failures, retentionFailure(err))
		}
		if err == nil && more {
			steps = append(steps, step)
		}
		if !waitRetentionBatch(ctx) {
			return errors.Join(failures, ctx.Err())
		}
	}
	return failures
}

// retentionFailure leaves transient contention for a later pass without marking cleanup failed.
func retentionFailure(err error) error {
	if retentionContended(err) {
		return nil
	}
	return err
}

// retentionContended recognizes short database lock and statement deadlines as deferred work.
func retentionContended(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "55P03" || pgErr.Code == "57014" || pgErr.Code == "40P01")
}

// waitRetentionBatch allows cancellation during the maintenance throttle interval.
func waitRetentionBatch(ctx context.Context) bool {
	timer := time.NewTimer(retentionBatchDelay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// historyStep keeps a chronological cursor for this pass and revisits skipped rows next pass.
func (s *Store) historyStep(ctx context.Context, conn *pgx.Conn, cutoff time.Time, query, counter string, category maintenance.Category) retentionStep {
	var cursor retentionCursor
	return func() (bool, error) {
		started := time.Now()
		count, next, err := pruneHistoryBatch(ctx, conn, cutoff, query, counter, cursor)
		s.observeRetentionBatch(category, started, count, err)
		if err == nil && count > 0 {
			cursor = next
		}
		return count > 0, err
	}
}

// pingHistoryStep visits one signal page at a time and persists progress across worker restarts.
func (s *Store) pingHistoryStep(ctx context.Context, conn *pgx.Conn, limit int, removed *bool) retentionStep {
	var deleted bool
	return func() (bool, error) {
		started := time.Now()
		count, end, err := prunePingHistoryBatch(ctx, conn, limit)
		s.observeRetentionBatch(maintenance.Pings, started, count, err)
		deleted = deleted || count > 0
		*removed = *removed || count > 0
		// Finish the sweep before starting another. Remaining excess is visited on the next pass.
		if end && deleted && err == nil {
			deleted = false
			return true, nil
		}
		return !end, err
	}
}

// prunePingHistoryBatch commits bounded deletions and advances the durable page cursor.
func prunePingHistoryBatch(ctx context.Context, conn *pgx.Conn, limit int) (int64, bool, error) {
	var count int64
	var next *string
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		// Compute each signal's count boundary once and share the batch quota across eligible signals.
		return tx.QueryRow(ctx, `
WITH page AS MATERIALIZED (
    SELECT id
    FROM signals
    WHERE id >= coalesce((SELECT nullif(ping_cursor, '')::uuid FROM maintenance_status WHERE singleton),
                         '00000000-0000-0000-0000-000000000000'::uuid)
      AND id IS DISTINCT FROM (SELECT nullif(ping_cursor, '')::uuid FROM maintenance_status WHERE singleton)
    ORDER BY id
    LIMIT $1
), boundaries AS MATERIALIZED (
    SELECT p.id, boundary.occurred_at, boundary.event_id
    FROM page p
    CROSS JOIN LATERAL (
        SELECT occurred_at, id AS event_id FROM signal_events
        WHERE signal_id = p.id AND kind = 'ping'
        ORDER BY occurred_at DESC, id DESC OFFSET $2 LIMIT 1
    ) boundary
), candidates AS MATERIALIZED (
    SELECT e.id
    FROM boundaries b
    CROSS JOIN LATERAL (
        SELECT e.id FROM signal_events e
        WHERE e.signal_id = b.id AND e.kind = 'ping'
          AND (e.occurred_at, e.id) <= (b.occurred_at, b.event_id)
          AND NOT EXISTS (SELECT 1 FROM notification_deliveries n WHERE n.event_id = e.id)
          AND NOT EXISTS (SELECT 1 FROM deliveries d WHERE d.event_id = e.id)
        ORDER BY e.occurred_at, e.id
        LIMIT (SELECT greatest(1, $3::bigint / greatest(1, count(*))) FROM boundaries)
        FOR UPDATE OF e SKIP LOCKED
    ) e
    LIMIT $3
), removed AS (
    DELETE FROM signal_events e USING candidates c WHERE e.id = c.id RETURNING e.id
), progress AS (
    SELECT (SELECT count(*) FROM removed) AS deleted, (SELECT id::text FROM page ORDER BY id DESC LIMIT 1) AS next
)
UPDATE maintenance_status m
SET deleted_events = m.deleted_events + p.deleted,
    pruned_ping_events = m.pruned_ping_events + p.deleted,
    ping_cursor = coalesce(p.next, '')
FROM progress p
WHERE m.singleton
RETURNING p.deleted, p.next
`, pingRetentionSignalsPerBatch, limit, pingRetentionBatchSize).Scan(&count, &next)
	})
	if err != nil {
		return 0, false, err
	}
	return count, next == nil, nil
}

// pruneHistoryBatch commits deletions and their maintenance counter together before advancing the cursor.
func pruneHistoryBatch(ctx context.Context, conn *pgx.Conn, cutoff time.Time, query, counter string, cursor retentionCursor) (int64, retentionCursor, error) {
	var count, pings int64
	var next retentionCursor
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, query+pruneBatchResultSQL, cutoff, retentionBatchSize, cursor.at, cursor.id).Scan(&count, &pings, &next.at, &next.id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if counter == "" {
			return nil
		}
		return recordPrunedHistory(ctx, tx, counter, count, pings)
	})
	if err != nil {
		return 0, cursor, err
	}
	return count, next, nil
}

// recordPrunedHistory counts deleted ping events in the same transaction as their removal.
func recordPrunedHistory(ctx context.Context, tx pgx.Tx, counter string, count, pings int64) error {
	if counter == countPrunedEventsSQL {
		_, err := tx.Exec(ctx, counter, count, pings)
		return err
	}
	_, err := tx.Exec(ctx, counter, count)
	return err
}

// pruneSessionsBatch removes expired sessions and records progress in one transaction.
func pruneSessionsBatch(ctx context.Context, conn *pgx.Conn, cutoff int64) (int64, error) {
	var count int64
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
WITH candidates AS (
    SELECT token_hash FROM sessions WHERE expires_at <= $1
    ORDER BY expires_at, token_hash LIMIT $2 FOR UPDATE SKIP LOCKED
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
		return 0, err
	}
	return count, nil
}

// sessionHistoryStep observes committed session deletions like other retention categories.
func (s *Store) sessionHistoryStep(ctx context.Context, conn *pgx.Conn, cutoff int64) retentionStep {
	return func() (bool, error) {
		started := time.Now()
		count, err := pruneSessionsBatch(ctx, conn, cutoff)
		s.observeRetentionBatch(maintenance.Sessions, started, count, err)
		return count > 0, err
	}
}

// observeRetentionBatch records only committed primary records and classifies deferred work.
func (s *Store) observeRetentionBatch(category maintenance.Category, started time.Time, count int64, err error) {
	if s.maintenanceObserver == nil {
		return
	}
	outcome := maintenance.Success
	if err != nil {
		outcome = maintenance.Error
		count = 0
		if retentionContended(err) {
			outcome = maintenance.Deferred
		}
	}
	s.maintenanceObserver.ObserveBatch(category, outcome, count, time.Since(started))
}
