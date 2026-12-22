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
	// pingRetentionMinDelay keeps productive or unfinished sweeps responsive.
	pingRetentionMinDelay = time.Second
	// pingRetentionMaxDelay bounds idle count-retention polling.
	pingRetentionMaxDelay = time.Minute
)

// initializeSchedule preserves deadlines already due or claimed by a worker.
func (s *Store) initializeSchedule(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `
UPDATE maintenance_status
SET next_run = least(next_run, now() + $1::bigint * interval '1 microsecond'),
    next_ping_run = CASE
        WHEN NOT $2::boolean THEN NULL
        ELSE coalesce(next_ping_run, least(next_run, now() + interval '1 minute'))
    END,
    pending_pings = $2::boolean AND pending_pings,
    ping_delay_seconds = CASE WHEN $2::boolean THEN ping_delay_seconds ELSE 60 END
WHERE singleton AND state <> 'running'
`, s.maintenancePolicy.Interval.Microseconds(), s.maintenancePolicy.PingHistoryLimit > 0)
	return err
}

// MaintenanceStatus reads the persisted housekeeping state and counters.
func (s *Store) MaintenanceStatus(ctx context.Context) (maintenance.Status, error) {
	var status maintenance.Status
	err := s.db.QueryRow(ctx, `
SELECT
    state,
    next_run,
    CASE WHEN $1::boolean THEN coalesce(next_ping_run, next_run) END,
    started_at,
    finished_at,
    deleted_events,
    deleted_sessions,
    deleted_deliveries,
    pruned_ping_events, pending_general, pending_pings, last_successful_cleanup
FROM maintenance_status
WHERE singleton
`, s.maintenancePolicy.PingHistoryLimit > 0).Scan(
		&status.State,
		&status.Next,
		&status.NextPing,
		&status.Started,
		&status.Finished,
		&status.Events,
		&status.Sessions,
		&status.Deliveries,
		&status.PrunedPings,
		&status.PendingGeneral, &status.PendingPings, &status.LastCleanup,
	)
	status.Policy = s.maintenancePolicy
	return status, err
}

// RequestMaintenance makes persisted schedules due without applying the requesting process's policy.
func (s *Store) RequestMaintenance(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `
UPDATE maintenance_status
SET requested = true, next_run = least(next_run, now()),
    next_ping_run = CASE WHEN next_ping_run IS NOT NULL THEN least(next_ping_run, now()) END,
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
	defer closeWorkerConnection(conn)

	var locked bool
	if err := conn.QueryRow(ctx, `
SELECT pg_try_advisory_lock($1::int, 'maintenance_status'::regclass::oid::int)
`, workerLockNamespace).Scan(&locked); err != nil {
		return err
	}

	if !locked {
		return maintenance.ErrBusy
	}

	due, err := s.claimMaintenance(ctx, conn)
	if err != nil || (!due.general && !due.pings) {
		return err
	}

	started := time.Now()
	result, workErr := s.pruneHistory(ctx, conn, started, due)

	// Persist the final housekeeping state even if shutdown canceled the original work.
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), maintenanceFinishTimeout)
	defer cancel()

	err = s.finishMaintenance(finish, conn, due, result, workErr)
	err = errors.Join(workErr, err)
	if due.general && err == nil {
		sampleStorage(ctx, conn)
	}
	s.observeMaintenanceCycle(started, result.pendingGeneral > 0 || result.pingMore, err)
	return err
}

// maintenanceDue identifies the schedules claimed by one cooperative pass.
type maintenanceDue struct {
	// general selects age-based retention and expired sessions.
	general bool
	// pings selects count cleanup for detailed events in signal_events.
	pings bool
	// catchingUp selects the shorter yield after an unfinished sweep.
	catchingUp bool
	// pingDelay is the previous persisted count-retention backoff.
	pingDelay time.Duration
}

// claimMaintenance marks due work running while retaining its deadlines for crash recovery.
func (s *Store) claimMaintenance(ctx context.Context, conn *pgx.Conn) (maintenanceDue, error) {
	var due maintenanceDue
	var seconds int
	err := conn.QueryRow(ctx, `
UPDATE maintenance_status
SET state = 'running',
    requested = false,
    started_at = now(),
    finished_at = NULL,
    deleted_events = 0,
    deleted_sessions = 0,
    deleted_deliveries = 0
WHERE singleton
  AND (ping_revision IS NULL OR (ping_revision = $2 AND ping_capacity = $3))
  AND (
    next_run <= now()
    OR ($1::boolean AND coalesce(next_ping_run, next_run) <= now())
)
RETURNING next_run <= now(),
    $1::boolean AND coalesce(next_ping_run, next_run) <= now(),
    ping_delay_seconds,
    (next_run <= now() AND pending_general > 0) OR ($1::boolean AND coalesce(next_ping_run, next_run) <= now() AND pending_pings)
`, s.maintenancePolicy.PingHistoryLimit > 0, s.maintenancePolicy.PingHistoryRevision, s.maintenancePolicy.PingHistoryLimit).Scan(&due.general, &due.pings, &seconds, &due.catchingUp)
	if errors.Is(err, pgx.ErrNoRows) {
		return maintenanceDue{}, nil
	}
	due.pingDelay = time.Duration(seconds) * time.Second
	return due, err
}

// nextPingRetentionDelay backs off after empty sweeps and promptly revisits productive ones.
func nextPingRetentionDelay(previous time.Duration, more, deleted bool) time.Duration {
	if more || deleted {
		return pingRetentionMinDelay
	}
	return min(pingRetentionMaxDelay, max(pingRetentionMinDelay, previous*2))
}

// finishMaintenance independently advances only the schedules serviced by this pass.
func (s *Store) finishMaintenance(ctx context.Context, conn *pgx.Conn, due maintenanceDue, result retentionResult, workErr error) error {
	state, generalDelay := maintenance.Completed, s.maintenancePolicy.Interval
	if result.pendingGeneral > 0 {
		generalDelay = time.Second
	}
	pingDelay := nextPingRetentionDelay(due.pingDelay, result.pingMore, result.pingDeleted)
	if workErr != nil {
		state, generalDelay, pingDelay = maintenance.Failed, maintenanceFailureInterval, maintenanceFailureInterval
	}

	var pending int
	var pings bool
	err := conn.QueryRow(ctx, `
UPDATE maintenance_status
SET state = $1,
    finished_at = now(),
    next_run = CASE
        WHEN requested THEN now()
        WHEN $2::boolean THEN now() + $3::bigint * interval '1 microsecond'
        ELSE next_run
    END,
    next_ping_run = CASE
        WHEN NOT $4::boolean THEN NULL
        WHEN requested THEN now()
        WHEN $5::boolean THEN now() + $6::integer * interval '1 second'
        ELSE next_ping_run
    END,
    last_successful_cleanup = CASE
        WHEN $2 AND $7::integer = 0 AND $1 = 'completed' THEN now()
        ELSE last_successful_cleanup
    END,
    pending_general = CASE WHEN $2 THEN $7 ELSE pending_general END,
    pending_pings = $4 AND CASE WHEN $5 THEN $8 ELSE pending_pings END,
    ping_delay_seconds = CASE WHEN $5::boolean THEN $6::integer ELSE ping_delay_seconds END
WHERE singleton
RETURNING pending_general, pending_pings
`, state, due.general, generalDelay.Microseconds(), s.maintenancePolicy.PingHistoryLimit > 0, due.pings, int(pingDelay/time.Second), result.pendingGeneral, result.pingMore).Scan(&pending, &pings)
	if err == nil && s.maintenanceObserver != nil {
		s.maintenanceObserver.ObserveBacklog(pending, pings)
	}
	return err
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
