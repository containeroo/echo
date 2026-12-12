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
	maintenanceFailureInterval = time.Minute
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
    deleted_deliveries,
    pruned_ping_events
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
		&status.PrunedPings,
	)
	status.Policy = s.maintenancePolicy
	return status, err
}

// RequestMaintenance persists an idempotent request without performing housekeeping.
func (s *Store) RequestMaintenance(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `
UPDATE maintenance_status
SET requested = true, next_run = least(next_run, now()),
    state = CASE WHEN state = 'running' THEN state ELSE 'scheduled' END
WHERE singleton AND NOT requested
`)
	return err
}

// RunMaintenance holds a dedicated session lock across one cooperative pruning pass.
func (s *Store) RunMaintenance(ctx context.Context) error {
	config := s.db.Config().ConnConfig
	// Bound only maintenance statements, never the ingestion connection pool.
	if config.RuntimeParams == nil {
		config.RuntimeParams = make(map[string]string)
	}
	config.RuntimeParams["lock_timeout"] = "100ms"
	config.RuntimeParams["statement_timeout"] = "2s"
	conn, err := pgx.ConnectConfig(ctx, config)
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
    requested = false,
    started_at = now(),
    finished_at = NULL,
    deleted_events = 0,
    deleted_sessions = 0,
    deleted_deliveries = 0
WHERE singleton
  AND next_run <= now()
`)
	if err != nil {
		return err
	}

	if tag.RowsAffected() == 0 {
		return nil
	}

	started := time.Now()
	more, workErr := s.pruneHistory(ctx, conn, started)
	state, delay := maintenance.Completed, s.maintenancePolicy.Interval
	if more {
		delay = time.Second
	}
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
        WHEN requested THEN now()
        ELSE now() + $2::bigint * interval '1 microsecond'
    END
WHERE singleton
`, state, delay.Microseconds())
	result := errors.Join(workErr, err)
	s.observeMaintenanceCycle(started, more, result)
	return result
}

// SetMaintenanceObserver configures housekeeping instrumentation before starting workers.
func (s *Store) SetMaintenanceObserver(observer maintenance.Observer) {
	s.maintenanceObserver = observer
}

// observeMaintenanceCycle reports completed passes including their persisted result.
func (s *Store) observeMaintenanceCycle(started time.Time, more bool, err error) {
	if s.maintenanceObserver == nil {
		return
	}
	outcome := maintenance.Success
	if more {
		outcome = maintenance.Deferred
	}
	if err != nil {
		outcome = maintenance.Error
	}
	s.maintenanceObserver.ObserveCycle(outcome, time.Since(started))
}
