package signal

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/security"
)

const (
	// DefaultDeliveryWorkers is the default number of concurrent notification attempts.
	DefaultDeliveryWorkers = 4
	// MaxDeliveryWorkers bounds concurrent network sends.
	MaxDeliveryWorkers = 32
	// leaderRetryDelay sets the minimum delay between leadership attempts.
	leaderRetryDelay = 3 * time.Second
	// leaderRetryJitter spreads leadership attempts across replicas.
	leaderRetryJitter = 2 * time.Second
	// deliveryContentionDelay avoids spinning when due work is locked by another transaction.
	deliveryContentionDelay = 100 * time.Millisecond
	// workerErrorRetryDelay sets the delay after a failed worker cycle.
	workerErrorRetryDelay = 5 * time.Second
	// deliveryFallbackInterval bounds delays if a queue notification is missed.
	deliveryFallbackInterval = 30 * time.Second
	// schedulerFallbackInterval bounds delays if a scheduler wake-up is missed.
	schedulerFallbackInterval = 30 * time.Second
)

// DeliveryResult describes a committed delivery attempt, including a scheduled retry.
type DeliveryResult struct {
	// Attempted reports whether a due notification was processed.
	Attempted bool
	// Failure describes a rejected delivery after its outcome was persisted.
	Failure error
	// Status records whether the committed attempt delivered, retries or exhausted its budget.
	Status DeliveryStatus
	// Diagnostic is the safe persisted failure category.
	Diagnostic string
	// DeliveryID identifies the durable event and receiver pair.
	DeliveryID string
	// ReceiverID identifies the notification destination.
	ReceiverID string
	// SignalID identifies the monitored signal.
	SignalID string
	// Attempt is the lifetime attempt number.
	Attempt int
}

// Queue provides durable scheduling, delivery, and worker leadership operations.
type Queue interface {
	maintenance.Store
	// WithWorkerLeadership runs a worker session with schedule and delivery wakeups.
	WithWorkerLeadership(context.Context, func(context.Context, <-chan struct{}, <-chan struct{})) error
	// MarkMissing commits one batch of due monitoring changes and returns the number of processed signals.
	MarkMissing(context.Context) (int, error)
	// NextSignalDeadline returns the next monitored deadline.
	NextSignalDeadline(context.Context) (time.Time, error)
	// NextDeliveryDeadline returns the next queued notification deadline.
	NextDeliveryDeadline(context.Context) (time.Time, error)
	DeliveryQueue
}

// DeliverySubscriber starts an independent dispatcher wake-up session.
type DeliverySubscriber interface {
	// WithDeliveryNotifications subscribes before starting the dispatcher callback.
	WithDeliveryNotifications(context.Context, func(context.Context, <-chan struct{})) error
}

// RunSchedulerWorker elects one scheduler and rereads durable deadlines after each election.
func RunSchedulerWorker(ctx context.Context, q Queue, logger *slog.Logger, observer SchedulerObserver) {
	for ctx.Err() == nil {
		err := q.WithWorkerLeadership(ctx, func(leader context.Context, schedule, _ <-chan struct{}) {
			runScheduler(leader, q, logger, schedule, observer)
		})
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			logger.Error("scheduler leadership session failed", "event", "scheduler_leadership_failed", "error_kind", security.ErrorKind(err))
		}
		waitUntil(ctx, nil, time.Now().Add(leaderRetryDelay+rand.N(leaderRetryJitter)))
	}
}

// RunDispatcher reconnects its notification session and drains durable delivery work independently.
func RunDispatcher(ctx context.Context, subscriber DeliverySubscriber, q Queue, send func(context.Context, Receiver, Event) error, logger *slog.Logger, workers int) {
	for ctx.Err() == nil {
		err := subscriber.WithDeliveryNotifications(ctx, func(session context.Context, wake <-chan struct{}) {
			runDeliveryWorkers(session, q, send, logger, wake, workers)
		})
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			logger.Error("dispatcher session failed", "event", "dispatcher_session_failed", "error_kind", security.ErrorKind(err))
		}
		waitUntil(ctx, nil, time.Now().Add(leaderRetryDelay+rand.N(leaderRetryJitter)))
	}
}

// RunWorkers competes for leadership until shutdown and resumes durable work after each election.
func RunWorkers(ctx context.Context, q Queue, send func(context.Context, Receiver, Event) error, logger *slog.Logger, deliveryWorkers int, observer SchedulerObserver) {
	for ctx.Err() == nil {
		err := q.WithWorkerLeadership(ctx, func(leader context.Context, schedule, delivery <-chan struct{}) {
			runLeader(leader, q, send, logger, schedule, delivery, deliveryWorkers, observer)
		})

		if ctx.Err() != nil {
			return
		}

		if err != nil {
			logger.Error("worker leadership session failed",
				"event", "worker_leadership_failed",
				"error_kind", security.ErrorKind(err),
			)
		}

		waitUntil(ctx, nil, time.Now().Add(leaderRetryDelay+rand.N(leaderRetryJitter)))
	}
}

// runScheduled drains ready work before waiting for a committed change or the earliest deadline.
func runScheduled(ctx context.Context, wake <-chan struct{}, logger *slog.Logger, cycle func() (time.Time, error), onWake func(SchedulerWake)) {
	runScheduledWithFallback(ctx, wake, logger, cycle, onWake, 0)
}

// runScheduledWithFallback optionally rereads durable work after a bounded idle period.
func runScheduledWithFallback(ctx context.Context, wake <-chan struct{}, logger *slog.Logger, cycle func() (time.Time, error), onWake func(SchedulerWake), fallback time.Duration) {
	for ctx.Err() == nil {
		deadline, err := cycle()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			logger.Error("worker cycle failed",
				"event", "worker_cycle_failed",
				"error_kind", security.ErrorKind(err),
				"operation", workerOperation(err),
			)
			reason := waitUntil(ctx, nil, time.Now().Add(workerErrorRetryDelay))
			if reason == WakeDeadline && onWake != nil {
				onWake(WakeRetry)
			}
			continue
		}
		reason := waitUntilWithFallback(ctx, wake, deadline, fallback)
		if reason != WakeCanceled && onWake != nil {
			onWake(reason)
		}
	}
}

// waitUntil blocks until the next persisted deadline or cancellation.
func waitUntil(ctx context.Context, wake <-chan struct{}, deadline time.Time) SchedulerWake {
	return waitUntilWithFallback(ctx, wake, deadline, 0)
}

// waitUntilWithFallback distinguishes periodic checks from actual deadlines.
func waitUntilWithFallback(ctx context.Context, wake <-chan struct{}, deadline time.Time, fallback time.Duration) SchedulerWake {
	var due <-chan time.Time // a nil channel disables the timer case when there is no pending deadline
	if !deadline.IsZero() {
		timer := time.NewTimer(time.Until(deadline))
		defer timer.Stop()
		due = timer.C
	}
	var check <-chan time.Time
	if fallback > 0 {
		timer := time.NewTimer(fallback)
		defer timer.Stop()
		check = timer.C
	}

	select {
	case <-ctx.Done():
		return WakeCanceled
	case <-wake:
		return WakeNotification
	case <-due:
		return WakeDeadline
	case <-check:
		return WakeFallback
	}
}

// runLeader runs the independent maintenance, schedule and delivery loops for one leadership session.
func runLeader(
	ctx context.Context,
	q Queue,
	send func(context.Context, Receiver, Event) error,
	logger *slog.Logger,
	schedule, delivery <-chan struct{},
	deliveryWorkers int,
	observer SchedulerObserver,
) {
	logger.Info("acquired worker leadership",
		"event", "worker_leadership_acquired",
		"delivery_workers", deliveryWorkers,
	)
	defer logger.Info("released worker leadership",
		"event", "worker_leadership_released",
	)

	var workers sync.WaitGroup
	workers.Go(func() { maintenance.Run(ctx, q, logger) })
	workers.Go(func() {
		runScheduler(ctx, q, logger.With("worker", "schedule"), schedule, observer)
	})
	runDeliveryWorkers(ctx, q, send, logger, delivery, deliveryWorkers)
	workers.Wait()
}

// scheduleCycle commits one batch before calculating the next deadline, which may still be overdue.
func scheduleCycle(ctx context.Context, q Queue) (time.Time, error) {
	if _, err := q.MarkMissing(ctx); err != nil {
		return time.Time{}, operationError("mark missing", err)
	}
	deadline, err := q.NextSignalDeadline(ctx)
	return deadline, operationError("next signal deadline", err)
}

// deliveryCycle drains due notifications before calculating the next retry deadline.
func deliveryCycle(
	ctx context.Context,
	q Queue,
	send func(context.Context, Receiver, Event) error,
	logger *slog.Logger,
) (time.Time, error) {
	for ctx.Err() == nil {
		result, err := DeliverNext(ctx, q, send)
		if err != nil {
			return time.Time{}, err
		}

		if !result.Attempted {
			deadline, err := q.NextDeliveryDeadline(ctx)
			return nextDeliveryWake(deadline, time.Now()), operationError("next delivery deadline", err)
		}

		if result.Failure != nil {
			// The retry or terminal failure was committed; continue processing other eligible assignments.
			logger.WarnContext(ctx, "notification delivery failed",
				"event", "notification_delivery_failed",
				"delivery_id", result.DeliveryID,
				"receiver_id", result.ReceiverID,
				"signal_id", result.SignalID,
				"attempt", result.Attempt,
				"status", result.Status,
				"diagnostic", result.Diagnostic,
			)
		}
	}

	return time.Time{}, ctx.Err()
}

// nextDeliveryWake delays another attempt briefly when a due row could not be leased.
func nextDeliveryWake(deadline, now time.Time) time.Time {
	if deadline.IsZero() || deadline.After(now) {
		return deadline
	}
	return now.Add(deliveryContentionDelay)
}

// runDeliveryWorkers broadcasts durable-work wakeups to every independent delivery loop.
func runDeliveryWorkers(
	ctx context.Context,
	q Queue,
	send func(context.Context, Receiver, Event) error,
	logger *slog.Logger,
	wake <-chan struct{},
	count int,
) {
	var workers sync.WaitGroup
	channels := make([]chan struct{}, count)
	for i := range channels {
		channels[i] = make(chan struct{}, 1)
		workerLogger := logger.With("worker", "delivery", "worker_id", i+1)

		workers.Go(func() {
			workerLogger.Debug("delivery worker started",
				"event", "delivery_worker_started",
			)
			defer workerLogger.Debug("delivery worker stopped",
				"event", "delivery_worker_stopped",
			)

			runScheduled(ctx, channels[i], workerLogger, func() (time.Time, error) {
				return deliveryCycle(ctx, q, send, workerLogger)
			}, nil)
		})
	}
	defer workers.Wait()
	fallback := time.NewTicker(deliveryFallbackInterval)
	defer fallback.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-fallback.C:
			broadcastDeliveryWake(channels)
		case _, ok := <-wake:
			if !ok {
				wake = nil
				continue
			}
			broadcastDeliveryWake(channels)
		}
	}
}

// broadcastDeliveryWake coalesces notifications independently for each worker.
func broadcastDeliveryWake(channels []chan struct{}) {
	for _, wake := range channels {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

// workerOperationError carries an operator-safe stage without exposing database messages.
type workerOperationError struct {
	// operation names the failed operation.
	operation string
	// cause preserves the underlying error for inspection.
	cause error
}

// Error returns a safe stage description.
func (e *workerOperationError) Error() string { return e.operation }

// Unwrap exposes the underlying error to errors.Is and errors.As.
func (e *workerOperationError) Unwrap() error { return e.cause }

// operationError annotates a failed worker operation.
func operationError(operation string, err error) error {
	if err == nil {
		return nil
	}
	return &workerOperationError{
		operation: operation,
		cause:     err,
	}
}

// workerOperation extracts only an internally assigned operation name.
func workerOperation(err error) string {
	if stage, ok := errors.AsType[*workerOperationError](err); ok {
		return stage.operation
	}
	return "cycle"
}
