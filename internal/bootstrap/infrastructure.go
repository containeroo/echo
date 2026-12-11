package bootstrap

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/containeroo/echo/internal/cli"
	"github.com/containeroo/echo/internal/icon"
	"github.com/containeroo/echo/internal/metrics"
	"github.com/containeroo/echo/internal/notification"
	"github.com/containeroo/echo/internal/postgres"
	"github.com/containeroo/echo/internal/signal"
	presets "github.com/containeroo/echo/templates"
)

// Infrastructure owns the PostgreSQL connection and worker dependencies.
type Infrastructure struct {
	// store persists all application state in PostgreSQL.
	store *postgres.Store
	// icons holds the immutable startup-loaded receiver artwork.
	icons *icon.Catalog
	// presets holds the startup-loaded notification catalog shared by provisioning and the UI.
	presets presets.Catalog
	// metrics owns optional application and worker instrumentation.
	metrics *metrics.Registry
	// deliveryWorkers bounds concurrent queued sends.
	deliveryWorkers int
	// notifications delivers both queued events and manual receiver tests.
	notifications *notification.Sender
}

// NewInfrastructure opens and migrates the configured PostgreSQL database.
func NewInfrastructure(ctx context.Context, cfg cli.Flags, logger *slog.Logger, version string) (*Infrastructure, error) {
	catalog, err := icon.Load(cfg.IconDirectory)
	if err != nil {
		return nil, fmt.Errorf("load receiver icons: %w", err)
	}

	notificationPresets, err := loadNotificationPresets(cfg.TemplateDirectories)
	if err != nil {
		return nil, err
	}

	store, err := postgres.Open(
		ctx,
		cfg.Database.URL,
		cfg.ReceiverEncryptionKey,
		cfg.Database.MaxConns,
		cfg.Database.MinIdleConns,
		logger,
		catalog,
		cfg.Housekeeping,
		cfg.Retry,
	)
	if err != nil {
		return nil, err
	}

	sender := notification.NewSender(version)
	sender.SetLogger(logger.With("component", "notification"))
	sender.SetPublicURL(cfg.Server.PublicURL, cfg.Server.RoutePrefix)

	registry := metrics.NewRegistry(cfg.Metrics, version, store.OperationalSnapshot)
	registry.RegisterPool(store.PoolStats)

	return &Infrastructure{
		deliveryWorkers: cfg.DeliveryWorkers,
		store:           store,
		icons:           catalog,
		presets:         notificationPresets,
		metrics:         registry,
		notifications:   sender,
	}, nil
}

// Close releases the infrastructure's database connections.
func (i *Infrastructure) Close() { i.store.Close() }

// Workers owns the background signal and notification loops.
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

// RunWorker starts monitoring and notification delivery under the application context.
func (i *Infrastructure) RunWorker(ctx context.Context, logger *slog.Logger) *Workers {
	workerCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})

	go func() {
		defer close(done)
		signal.RunWorkers(
			workerCtx,
			i.metrics.InstrumentQueue(i.store),
			i.metrics.InstrumentSender(i.notifications.Send),
			logger,
			i.deliveryWorkers,
			i.metrics.SchedulerObserver(),
		)
	}()

	return &Workers{
		cancel: cancel,
		done:   done,
	}
}
