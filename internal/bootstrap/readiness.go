package bootstrap

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/containeroo/echo/internal/role"
)

// roleReadiness tracks worker availability independently of the database connection pool.
type roleReadiness struct {
	// scheduler reports a healthy elected session or standby election.
	scheduler atomic.Bool
	// dispatcher reports a live subscription with at least one healthy delivery worker.
	dispatcher atomic.Bool
	// maintenance reports the most recent successful housekeeping check or run.
	maintenance atomic.Bool
}

// Ready checks PostgreSQL and only the background roles enabled in this process.
func (i *Infrastructure) Ready(ctx context.Context) error {
	if i.store == nil {
		return i.statusReader.Ready(ctx)
	}
	if err := i.store.PingDatabase(ctx); err != nil {
		return err
	}

	return i.readiness.check(i.roles)
}

// check rejects readiness until every configured background role can perform its duties.
func (r *roleReadiness) check(roles role.Set) error {
	if roles.Enabled(role.Scheduler) && !r.scheduler.Load() {
		return errors.New("scheduler unavailable")
	}
	if roles.Enabled(role.Dispatcher) && !r.dispatcher.Load() {
		return errors.New("dispatcher unavailable")
	}
	if roles.Enabled(role.Maintenance) && !r.maintenance.Load() {
		return errors.New("maintenance unavailable")
	}

	return nil
}
