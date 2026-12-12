package bootstrap

import (
	"context"
	"log/slog"
	"sync"

	"github.com/containeroo/echo/internal/cli"
	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/signal"
)

// Workers owns a cancellable group of background components.
type Workers struct {
	// cancel requests that the worker goroutines stop.
	cancel context.CancelFunc
	// done closes when all worker goroutines have stopped.
	done <-chan struct{}
}

// Close cancels the loops and waits for their database work to finish; nil is a no-op.
func (w *Workers) Close() {
	if w == nil {
		return
	}

	w.cancel()
	<-w.done
}

// dispatcherSubscription tracks whether an independent dispatcher is connected.
type dispatcherSubscription struct {
	// infrastructure owns the store and readiness state.
	infrastructure *Infrastructure
}

// WithDeliveryNotifications tracks the active callback around the database subscription.
func (d dispatcherSubscription) WithDeliveryNotifications(ctx context.Context, run func(context.Context, <-chan struct{})) error {
	return d.infrastructure.store.WithDeliveryNotifications(ctx, func(session context.Context, wake <-chan struct{}) {
		d.infrastructure.dispatcherReady.Store(true)
		defer d.infrastructure.dispatcherReady.Store(false)
		run(session, wake)
	})
}

// RunComponents starts each selected background role under a shared cancellation context.
func (i *Infrastructure) RunComponents(ctx context.Context, roles []string, logger *slog.Logger) *Workers {
	workerCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	queue := i.metrics.InstrumentQueue(i.store)

	go func() {
		defer close(done)
		var workers sync.WaitGroup
		for _, role := range roles {
			switch role {
			case cli.RoleScheduler:
				workers.Go(func() {
					signal.RunSchedulerWorker(
						workerCtx,
						queue,
						logger.With("worker", "schedule"),
						i.metrics.SchedulerObserver(),
					)
				})
			case cli.RoleDispatcher:
				workers.Go(func() {
					signal.RunDispatcher(
						workerCtx,
						dispatcherSubscription{infrastructure: i},
						queue,
						i.metrics.InstrumentSender(i.notifications.Send),
						logger.With("worker", "dispatcher"),
						i.deliveryWorkers,
					)
				})
			case cli.RoleMaintenance:
				workers.Go(func() {
					maintenance.Run(workerCtx, queue, logger)
				})
			}
		}
		workers.Wait()
	}()

	return &Workers{
		cancel: cancel,
		done:   done,
	}
}
