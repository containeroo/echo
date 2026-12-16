package signal

import (
	"context"
	"log/slog"
	"time"
)

// SchedulerWake identifies a consumed scheduler wakeup, not a raw database notification.
type SchedulerWake string

const (
	// WakeNotification identifies a committed-change notification.
	WakeNotification SchedulerWake = "notification"
	// WakeDeadline identifies an elapsed monitoring deadline.
	WakeDeadline SchedulerWake = "deadline"
	// WakeRetry identifies an elapsed storage-error backoff.
	WakeRetry SchedulerWake = "retry"
	// WakeFallback identifies a periodic check for missed wakeups.
	WakeFallback SchedulerWake = "fallback"
	// WakeCanceled identifies cancellation and is not counted as a wakeup.
	WakeCanceled SchedulerWake = "canceled"
)

// SchedulerObserver records scheduler loop activity independently of persistence.
type SchedulerObserver interface {
	// RecordSchedulerCycle observes a completed scheduler cycle, including failures.
	RecordSchedulerCycle(time.Duration, error)
	// RecordSchedulerWake counts a consumed wakeup.
	RecordSchedulerWake(SchedulerWake)
}

// runScheduler instruments the existing scheduler loop when an observer is configured.
func runScheduler(ctx context.Context, q SchedulerStore, logger *slog.Logger, wake <-chan struct{}, observer SchedulerObserver, onReady func(bool)) {
	cycle := func() (time.Time, error) {
		deadline, err := scheduleCycle(ctx, q)
		onReady(err == nil && ctx.Err() == nil)
		return deadline, err
	}
	if observer == nil {
		runScheduledWithFallback(ctx, wake, logger, cycle, nil, schedulerFallbackInterval)
		return
	}
	runScheduledWithFallback(ctx, wake, logger, func() (time.Time, error) {
		start := time.Now()
		deadline, err := cycle()
		observer.RecordSchedulerCycle(time.Since(start), err)
		return deadline, err
	}, observer.RecordSchedulerWake, schedulerFallbackInterval)
}
