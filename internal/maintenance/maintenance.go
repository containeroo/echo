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

// Retention is the default availability window.
const Retention = 30 * 24 * time.Hour

// ErrBusy indicates another replica already owns the housekeeping lock.
var ErrBusy = errors.New("database maintenance is already running")

// Status describes the last housekeeping run and its next scheduled execution.
type Status struct {
	// State identifies whether housekeeping is scheduled, running, completed, or failed.
	State State
	// Next is the persisted deadline for general housekeeping.
	Next time.Time
	// NextPing is the next count-retention deadline, or nil when disabled.
	NextPing *time.Time
	// Started is the timestamp of the most recent housekeeping start.
	Started *time.Time
	// Finished is the timestamp of the most recent housekeeping completion.
	Finished *time.Time
	// Events counts signal events removed by the last housekeeping run.
	Events int64
	// PrunedPings counts ordinary ping events removed by maintenance since the schema upgrade.
	PrunedPings int64
	// Deliveries counts terminal notification records removed by the last housekeeping run.
	Deliveries int64
	// Policy contains the configured retention and schedule.
	Policy Policy
	// LastCleanup records the last completed general sweep without pending categories.
	LastCleanup *time.Time
	// PendingGeneral counts general cleanup sweeps still unfinished after the last pass.
	PendingGeneral int
	// PendingPings reports an unfinished count-based ping sweep.
	PendingPings bool
	// PendingSignals counts distinct signals awaiting pruning.
	PendingSignals int64
	// Reconciled is the completion time of the last queue reconciliation.
	Reconciled *time.Time
	// Sessions counts expired sessions removed by the last housekeeping run.
	Sessions int64
}

// Duration returns elapsed time for a finished pass, rounded for display.
func (s Status) Duration() string {
	if s.Started == nil || s.Finished == nil {
		return "—"
	}
	elapsed := s.Finished.Sub(*s.Started)
	if elapsed < time.Millisecond {
		return "<1ms"
	}
	return elapsed.Round(time.Millisecond).String()
}

// requestPollInterval bounds the delay before a worker observes a manual request.
const requestPollInterval = 5 * time.Second

// Store persists housekeeping state and executes due work in the maintenance role.
type Store interface {
	// PollMaintenance reads the last run and next deadline.
	PollMaintenance(context.Context) (Status, error)
	// RunMaintenance executes one due housekeeping pass.
	RunMaintenance(context.Context) error
}

// RequestStore is the browser's narrow housekeeping interface; it cannot execute cleanup.
type RequestStore interface {
	// Storage loads the admin dashboard with an optional oldest-event scan.
	Storage(context.Context, bool) (Storage, error)
	// MaintenanceStatus reads the last run and next deadline.
	MaintenanceStatus(context.Context) (Status, error)
	// RequestMaintenance schedules a background pass.
	RequestMaintenance(context.Context) error
}

// Run checks the persisted deadline on election and sleeps between maintenance runs.
func Run(ctx context.Context, store Store, logger *slog.Logger, onReady func(bool)) {
	if onReady == nil {
		onReady = func(bool) {}
	}
	defer onReady(false)

	for ctx.Err() == nil {
		delay, ready := maintenanceCycle(ctx, store, logger)
		onReady(ready && ctx.Err() == nil)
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

// maintenanceCycle returns the next polling delay and whether housekeeping is available.
func maintenanceCycle(ctx context.Context, store Store, logger *slog.Logger) (time.Duration, bool) {
	status, err := store.PollMaintenance(ctx)
	if err != nil {
		return maintenanceRetryDelay(ctx, logger, "read maintenance deadline", err), false
	}
	next := status.Next
	if status.NextPing != nil && status.NextPing.Before(next) {
		next = *status.NextPing
	}
	delay := time.Until(next)
	if delay > 0 {
		return min(delay, requestPollInterval), true
	}
	if err := store.RunMaintenance(ctx); err != nil {
		return maintenanceRetryDelay(ctx, logger, "run maintenance", err), errors.Is(err, ErrBusy)
	}
	return 0, true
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
