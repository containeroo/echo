// Package maintenance schedules database housekeeping on the elected worker replica.
package maintenance

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/containeroo/echo/internal/security"
)

// maintenancePollRetryDelay sets the polling delay when housekeeping cannot be run.
const maintenancePollRetryDelay = time.Minute

// Retention is the maximum age of completed signal events retained by housekeeping.
const Retention = 30 * 24 * time.Hour

// ErrBusy indicates another replica already owns the housekeeping lock.
var ErrBusy = errors.New("database maintenance is already running")

// Status describes the last housekeeping run and its next scheduled execution.
type Status struct {
	// State identifies whether housekeeping is scheduled, running, completed, or failed.
	State State
	// Next is the persisted deadline for the next scheduled housekeeping run.
	Next time.Time
	// Started is the timestamp of the most recent housekeeping start.
	Started *time.Time
	// Finished is the timestamp of the most recent housekeeping completion.
	Finished *time.Time
	// Events counts signal events removed by the last housekeeping run.
	Events int64
	// Deliveries counts terminal notification records removed by the last housekeeping run.
	Deliveries int64
	// Policy contains the configured retention and schedule.
	Policy Policy
	// Sessions counts expired sessions removed by the last housekeeping run.
	Sessions int64
}

// Store persists housekeeping state and coordinates manual or scheduled runs.
type Store interface {
	// MaintenanceStatus reads the last run and next deadline.
	MaintenanceStatus(context.Context) (Status, error)
	// RunMaintenance executes housekeeping if manual or due.
	RunMaintenance(context.Context, bool) error
}

// Run checks the persisted deadline on election and sleeps between maintenance runs.
func Run(ctx context.Context, store Store, logger *slog.Logger) {
	for ctx.Err() == nil {
		delay := maintenanceCycle(ctx, store, logger)
		if ctx.Err() != nil {
			return
		}
		// A completed run requires a fresh persisted deadline rather than another timer.
		if delay <= 0 {
			continue
		}
		if !waitForMaintenance(ctx, delay) {
			return
		}
	}
}

// maintenanceCycle runs due work or returns the delay until the next persisted deadline.
func maintenanceCycle(ctx context.Context, store Store, logger *slog.Logger) time.Duration {
	status, err := store.MaintenanceStatus(ctx)
	if err != nil {
		return maintenanceRetryDelay(ctx, logger, "read maintenance deadline", err)
	}
	delay := time.Until(status.Next)
	if delay > 0 {
		return delay
	}
	if err := store.RunMaintenance(ctx, false); err != nil {
		return maintenanceRetryDelay(ctx, logger, "run maintenance", err)
	}
	return 0
}

// maintenanceRetryDelay backs off after failure without logging contention or cancellation.
func maintenanceRetryDelay(ctx context.Context, logger *slog.Logger, operation string, err error) time.Duration {
	if ctx.Err() == nil && !errors.Is(err, ErrBusy) {
		logger.ErrorContext(ctx, "database maintenance failed",
			"event", "maintenance_failed",
			"operation", operation,
			"error_kind", security.ErrorKind(err),
		)
	}
	return maintenancePollRetryDelay
}

// waitForMaintenance sleeps until the next cycle or cancellation.
func waitForMaintenance(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// State describes the persisted maintenance lifecycle.
type State string

const (
	// Scheduled identifies the initial persisted state before the first run.
	Scheduled State = "scheduled"
	// Running identifies a maintenance run in progress.
	Running State = "running"
	// Completed identifies a successful maintenance run.
	Completed State = "completed"
	// Failed identifies an unsuccessful maintenance run.
	Failed State = "failed"
)
