package bootstrap

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync/atomic"

	"github.com/containeroo/echo/internal/cli"
	"github.com/containeroo/echo/internal/icon"
	"github.com/containeroo/echo/internal/metrics"
	"github.com/containeroo/echo/internal/notification"
	"github.com/containeroo/echo/internal/postgres"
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
	// dispatcherEnabled requires a live notification subscription for readiness.
	dispatcherEnabled bool
	// dispatcherReady reports an active dispatcher notification session.
	dispatcherReady atomic.Bool
}

// NewInfrastructure opens and migrates the configured PostgreSQL database.
func NewInfrastructure(ctx context.Context, cfg cli.Flags, logger *slog.Logger, version string) (*Infrastructure, error) {
	serverRole := slices.Contains(cfg.Roles, cli.RoleServer)
	maintenanceRole := slices.Contains(cfg.Roles, cli.RoleMaintenance)

	iconDirectory := ""
	if serverRole {
		iconDirectory = cfg.IconDirectory
	}
	catalog, err := icon.Load(iconDirectory)
	if err != nil {
		return nil, fmt.Errorf("load receiver icons: %w", err)
	}

	var notificationPresets presets.Catalog
	if serverRole {
		notificationPresets, err = loadNotificationPresets(cfg.TemplateDirectories)
		if err != nil {
			return nil, err
		}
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

	if err := configureRoleStore(ctx, store, cfg.SchedulerBatchSize, maintenanceRole); err != nil {
		store.Close()
		return nil, err
	}

	sender := notification.NewSender(version)
	sender.SetLogger(logger.With("component", "notification"))
	sender.SetPublicURL(cfg.Server.PublicURL, cfg.Server.RoutePrefix)

	registry := metrics.NewRegistry(cfg.Metrics, version, store.OperationalSnapshot)
	roles := make([]string, 0, len(cfg.Roles))
	for _, role := range cfg.Roles {
		roles = append(roles, string(role))
	}
	registry.RegisterInstance(roles)
	registry.RegisterPool(store.PoolStats)
	if maintenanceRole {
		store.SetMaintenanceObserver(registry.MaintenanceObserver())
	}

	if slices.Contains(cfg.Roles, cli.RoleIngestion) && cfg.Ingestion.Size > 0 {
		if err := store.EnablePingBatching(cfg.Ingestion, registry.IngestionObserver()); err != nil {
			store.Close()
			return nil, fmt.Errorf("initialize ping batching: %w", err)
		}
	}

	return &Infrastructure{
		deliveryWorkers:   cfg.DeliveryWorkers,
		dispatcherEnabled: slices.Contains(cfg.Roles, cli.RoleDispatcher),
		store:             store,
		icons:             catalog,
		presets:           notificationPresets,
		metrics:           registry,
		notifications:     sender,
	}, nil
}

// configureRoleStore applies worker settings and initializes housekeeping only for its owning role.
func configureRoleStore(ctx context.Context, store *postgres.Store, schedulerBatchSize int, maintenanceRole bool) error {
	if err := store.SetSchedulerBatchSize(schedulerBatchSize); err != nil {
		return fmt.Errorf("initialize scheduler: %w", err)
	}

	if !maintenanceRole {
		return nil
	}
	if err := store.InitializeMaintenance(ctx); err != nil {
		return fmt.Errorf("initialize maintenance schedule: %w", err)
	}
	return nil
}

// Close releases the infrastructure's database connections.
func (i *Infrastructure) Close() { i.store.Close() }
