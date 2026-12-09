package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/containeroo/echo/internal/maintenance"
)

const (
	// maintenanceFailureInterval sets the persisted retry schedule after failed housekeeping.
	maintenanceFailureInterval = time.Hour
	// maintenanceFinishTimeout bounds persisting a housekeeping result after cancellation.
	maintenanceFinishTimeout = 3 * time.Second
)

// rescheduleMaintenance applies shorter configured intervals without postponing due or running work.
func (s *Store) rescheduleMaintenance(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `
UPDATE maintenance_status
SET next_run = least(next_run, now() + $1::bigint * interval '1 microsecond')
WHERE singleton AND state <> 'running'
`, s.maintenancePolicy.Interval.Microseconds())
	return err
}

// MaintenanceStatus reads the persisted housekeeping state and counters.
func (s *Store) MaintenanceStatus(ctx context.Context) (maintenance.Status, error) {
	var status maintenance.Status
	err := s.db.QueryRow(ctx, `
SELECT
    state,
    next_run,
    started_at,
    finished_at,
    deleted_events,
    deleted_sessions,
    deleted_deliveries
FROM maintenance_status
WHERE singleton
`).Scan(
		&status.State,
		&status.Next,
		&status.Started,
		&status.Finished,
		&status.Events,
		&status.Sessions,
		&status.Deliveries,
	)
	status.Policy = s.maintenancePolicy
	return status, err
}

// RunMaintenance holds a separate session lock across pruning and nontransactional VACUUM.
func (s *Store) RunMaintenance(ctx context.Context, manual bool) error {
	conn, err := pgx.ConnectConfig(ctx, s.db.Config().ConnConfig)
	if err != nil {
		return err
	}
	defer func() {
		closing, cancel := context.WithTimeout(context.Background(), connectionCloseTimeout)
		defer cancel()

		_ = conn.Close(closing)
	}()

	var locked bool
	if err := conn.QueryRow(ctx, `
SELECT pg_try_advisory_lock($1::int, 'maintenance_status'::regclass::oid::int)
`, workerLockNamespace).Scan(&locked); err != nil {
		return err
	}

	if !locked {
		return maintenance.ErrBusy
	}

	tag, err := conn.Exec(ctx, `
UPDATE maintenance_status
SET state = 'running',
    started_at = now(),
    finished_at = NULL,
    deleted_events = 0,
    deleted_sessions = 0,
    deleted_deliveries = 0
WHERE singleton
  AND ($1 OR next_run <= now())
`, manual)
	if err != nil {
		return err
	}

	if tag.RowsAffected() == 0 {
		return nil
	}

	workErr := s.pruneAndVacuum(ctx, conn)
	state, delay := maintenance.Completed, s.maintenancePolicy.Interval
	if workErr != nil {
		state, delay = maintenance.Failed, maintenanceFailureInterval
	}

	// Persist the final housekeeping state even if shutdown canceled the original work.
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), maintenanceFinishTimeout)
	defer cancel()

	_, err = conn.Exec(finish, `
UPDATE maintenance_status
SET state = $1,
    finished_at = now(),
    next_run = CASE
        WHEN $3 THEN next_run
        ELSE now() + $2::bigint * interval '1 microsecond'
    END
WHERE singleton
`, state, delay.Microseconds(), manual)
	return errors.Join(workErr, err)
}

// pruneAndVacuum removes expired data and analyzes the affected PostgreSQL tables.
func (s *Store) pruneAndVacuum(ctx context.Context, conn *pgx.Conn) error {
	now := time.Now()
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		cutoff := now.Add(-s.maintenancePolicy.HistoryRetention)
		// Running executions are retained until completed or timed out.
		if _, err := tx.Exec(ctx, `DELETE FROM signal_runs WHERE finished_at < $1`, cutoff); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM signal_pauses WHERE ended_at < $1`, cutoff); err != nil {
			return err
		}
		// Record the earliest trustworthy availability boundary even when an older event remains for delivery history.
		if _, err := tx.Exec(ctx, `
UPDATE signals
SET history_since = $1
WHERE history_since < $1
`, cutoff); err != nil {
			return err
		}
		deliveries, err := tx.Exec(ctx, `
DELETE FROM notification_deliveries
WHERE finished_at < $1
  AND status IN ('delivered', 'exhausted', 'cancelled')
`, now.Add(-s.maintenancePolicy.NotificationRetention))
		if err != nil {
			return err
		}
		events, err := tx.Exec(ctx, `
DELETE FROM signal_events e
WHERE occurred_at < $1
  AND NOT EXISTS (
    SELECT 1
    FROM notification_deliveries d
    WHERE d.event_id = e.id
)
  AND NOT EXISTS (
    SELECT 1
    FROM deliveries d
    WHERE d.event_id = e.id
)
`, cutoff)
		if err != nil {
			return err
		}

		sessions, err := tx.Exec(ctx, `
DELETE FROM sessions
WHERE expires_at <= $1
`, now.UnixNano())
		if err != nil {
			return err
		}

		_, err = tx.Exec(ctx, `
UPDATE maintenance_status
SET deleted_events = $1,
    deleted_sessions = $2,
    deleted_deliveries = $3
WHERE singleton
`, events.RowsAffected(), sessions.RowsAffected(), deliveries.RowsAffected())
		return err
	})
	if err != nil {
		return err
	}

	_, err = conn.Exec(ctx, `
VACUUM (ANALYZE)
    signal_events,
    signal_runs,
    signal_pauses,
    deliveries,
    notification_deliveries,
    delivery_attempts,
    signals,
    sessions,
    session_links
`)
	return err
}
