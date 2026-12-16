package bootstrap

import (
	"context"
	"log/slog"
	"slices"
	"sync"

	"github.com/containeroo/echo/internal/cli"
	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/signal"
)

// StartWorkers runs the selected background components under a shared cancellation context.
func (i *Infrastructure) StartWorkers(ctx context.Context, roles []cli.Role, logger *slog.Logger) *Workers {
	workerCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})

	go func() {
		defer close(done)
		var workers sync.WaitGroup
		if slices.Contains(roles, cli.RoleScheduler) {
			workers.Go(func() { i.runScheduler(workerCtx, logger) })
		}
		if slices.Contains(roles, cli.RoleDispatcher) {
			workers.Go(func() { i.runDispatcher(workerCtx, logger) })
		}
		if slices.Contains(roles, cli.RoleMaintenance) {
			workers.Go(func() { maintenance.Run(workerCtx, i.store, logger, i.readiness.maintenance.Store) })
		}
		workers.Wait()
	}()

	return &Workers{
		cancel: cancel,
		done:   done,
	}
}

// runScheduler runs the elected scheduler with deadline instrumentation.
func (i *Infrastructure) runScheduler(ctx context.Context, logger *slog.Logger) {
	signal.RunSchedulerWorker(
		ctx,
		i.metrics.InstrumentScheduler(i.store),
		logger.With("worker", "schedule"),
		i.metrics.SchedulerObserver(),
		i.readiness.scheduler.Store,
	)
}

// runDispatcher runs independent delivery workers and reports subscription and queue readiness.
func (i *Infrastructure) runDispatcher(ctx context.Context, logger *slog.Logger) {
	signal.RunDispatcher(
		ctx,
		i.store,
		i.metrics.InstrumentDelivery(i.store),
		i.metrics.InstrumentSender(i.notifications.Send),
		logger.With("worker", "dispatcher"),
		i.deliveryWorkers,
		i.readiness.dispatcher.Store,
	)
}
