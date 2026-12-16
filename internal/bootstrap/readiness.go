package bootstrap

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"

	"github.com/containeroo/echo/internal/cli"
)

// roleReadiness tracks worker availability independently of the database connection pool.
type roleReadiness struct {
	// roles contains the immutable startup role selection.
	roles []cli.Role
	// scheduler reports a healthy elected session or standby election.
	scheduler atomic.Bool
	// dispatcher reports a live subscription with at least one healthy delivery worker.
	dispatcher atomic.Bool
	// maintenance reports the most recent successful housekeeping check or run.
	maintenance atomic.Bool
}

// Ready checks PostgreSQL and only the background roles enabled in this process.
func (i *Infrastructure) Ready(ctx context.Context) error {
	if err := i.store.PingDatabase(ctx); err != nil {
		return err
	}

	return i.readiness.check()
}

// check rejects readiness until every configured background role can perform its duties.
func (r *roleReadiness) check() error {
	if slices.Contains(r.roles, cli.RoleScheduler) && !r.scheduler.Load() {
		return errors.New("scheduler unavailable")
	}
	if slices.Contains(r.roles, cli.RoleDispatcher) && !r.dispatcher.Load() {
		return errors.New("dispatcher unavailable")
	}
	if slices.Contains(r.roles, cli.RoleMaintenance) && !r.maintenance.Load() {
		return errors.New("maintenance unavailable")
	}

	return nil
}
