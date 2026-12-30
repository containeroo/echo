package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/containeroo/echo/internal/maintenance"
)

// PingHistoryLimit returns the capacity used by the schedule editor.
func (s *Store) PingHistoryLimit() int {
	return s.maintenancePolicy.PingHistoryLimit
}

// LoadPingHistoryPolicy reads the committed layout for a standalone web server.
func (s *Store) LoadPingHistoryPolicy(ctx context.Context) error {
	if s.maintenancePolicy.PingHistoryExplicit {
		return nil
	}

	var capacity int
	var revision *int
	err := s.db.QueryRow(ctx, `
SELECT ping_capacity, ping_revision FROM maintenance_status WHERE singleton
`).Scan(&capacity, &revision)
	if err != nil {
		return fmt.Errorf("read ping history policy: %w", err)
	}
	if revision != nil {
		s.maintenancePolicy.PingHistoryLimit = capacity
		s.maintenancePolicy.PingHistoryRevision = *revision
	}
	return nil
}

// InitializeMaintenance commits the ring layout and cleanup schedule before HTTP startup.
func (s *Store) InitializeMaintenance(ctx context.Context) error {
	policy := s.maintenancePolicy
	var started time.Time
	var previous int
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var err error
		previous, policy, err = lockPingPolicy(ctx, tx, policy)
		if err != nil {
			return err
		}

		limit, revision := policy.PingHistoryLimit, policy.PingHistoryRevision
		if previous != limit {
			started = time.Now()
			s.logger.InfoContext(ctx, "resizing ping history", "previous_limit", previous, "new_limit", limit, "revision", revision)
			if _, err := tx.Exec(ctx, "SELECT resize_ping_history($1)", limit); err != nil {
				return err
			}
		}

		if err := savePingPolicy(ctx, tx, revision, limit); err != nil {
			return err
		}

		if err := configureMetrics(ctx, tx, policy.MetricHistoryLimit); err != nil {
			return err
		}
		return initializeSchedule(ctx, tx, policy)
	})

	if err == nil {
		s.maintenancePolicy = policy
	}
	if started.IsZero() {
		return err
	}

	log := s.logger.With(
		"previous_limit", previous,
		"new_limit", policy.PingHistoryLimit,
		"revision", policy.PingHistoryRevision,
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
func lockPingPolicy(ctx context.Context, tx pgx.Tx, policy maintenance.Policy) (int, maintenance.Policy, error) {
	if _, err := tx.Exec(ctx, `
SELECT pg_advisory_xact_lock($1::int, 'maintenance_status'::regclass::oid::int)
`, workerLockNamespace); err != nil {
		return 0, policy, err
	}

	var current *int
	var previous int
	err := tx.QueryRow(ctx, `
SELECT ping_capacity, ping_revision FROM maintenance_status WHERE singleton FOR UPDATE
`).Scan(&previous, &current)
	if err != nil {
		return 0, policy, err
	}

	policy, err = resolvePingPolicy(policy, previous, current)
	return previous, policy, err
}

// resolvePingPolicy selects the requested or stored policy before resizing the ring.
func resolvePingPolicy(p maintenance.Policy, storedLimit int, storedRevision *int) (maintenance.Policy, error) {
	if storedRevision == nil || canApplyPingPolicy(p, storedLimit, *storedRevision) {
		return p, nil
	}

	if canAdoptStoredPingPolicy(p, storedLimit) {
		p.PingHistoryLimit = storedLimit
		p.PingHistoryRevision = *storedRevision
		return p, nil
	}

	return p, fmt.Errorf("ping history revision %d (limit %d) conflicts with database revision %d (limit %d): "+
		"use the current settings or increase --ping-history-revision",
		p.PingHistoryRevision, p.PingHistoryLimit, *storedRevision, storedLimit)
}

// canApplyPingPolicy accepts a newer revision or an exact match on restart.
func canApplyPingPolicy(p maintenance.Policy, storedLimit, storedRevision int) bool {
	return p.PingHistoryRevision > storedRevision ||
		(p.PingHistoryRevision == storedRevision && p.PingHistoryLimit == storedLimit)
}

// canAdoptStoredPingPolicy allows defaults to inherit a bounded limit. Unlimited history requires explicit consent.
func canAdoptStoredPingPolicy(p maintenance.Policy, storedLimit int) bool {
	return storedLimit > 0 && !p.PingHistoryExplicit &&
		p.PingHistoryLimit == maintenance.DefaultPingHistoryLimit && p.PingHistoryRevision == 0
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
