package bootstrap

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"github.com/containeroo/echo/internal/cli"
	"github.com/containeroo/echo/internal/icon"
	"github.com/containeroo/echo/internal/metrics"
	"github.com/containeroo/echo/internal/notification"
	"github.com/containeroo/echo/internal/postgres"
	"github.com/containeroo/echo/internal/role"
	presets "github.com/containeroo/echo/templates"
)

// Infrastructure owns the PostgreSQL connection and worker dependencies.
type Infrastructure struct {
	// roles is the immutable selection shared by worker startup and readiness.
	roles role.Set
	// statusReader exposes only the anonymous status projections.
	statusReader *postgres.StatusReader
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
	// readiness tracks the availability of the configured background roles.
	readiness roleReadiness
}

// NewInfrastructure opens the pool and dependencies required by the selected roles.
func NewInfrastructure(ctx context.Context, cfg cli.Flags, logger *slog.Logger, version string) (*Infrastructure, error) {
	if cfg.Roles.Only(role.Status) {
		return newStatusInfrastructure(ctx, cfg, version)
	}

	serverRole := cfg.Roles.Enabled(role.Server)
	maintenanceRole := cfg.Roles.Enabled(role.Maintenance)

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
		cfg.Database.URL.Reveal(),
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

	store.SetGroupQuotas(cfg.GroupQuotas)
	store.SetReportLimits(cfg.ReportLimits)
	if err := configureRoleStore(ctx, store, cfg.SchedulerBatchSize, maintenanceRole, serverRole); err != nil {
		store.Close()
		return nil, err
	}

	sender := notification.NewSender(version)
	sender.SetLogger(logger.With("component", "notification"))
	sender.SetPublicURL(cfg.Server.PublicURL, cfg.Server.RoutePrefix)

	registry := metrics.NewRegistry(cfg.Metrics, version, store.OperationalSnapshot)
	registry.RegisterInstance(cfg.Roles.Names())
	registry.RegisterPool(store.PoolStats)
	if maintenanceRole {
		store.SetMaintenanceObserver(registry.MaintenanceObserver())
	}

	if cfg.Roles.Enabled(role.Ingestion) && cfg.Ingestion.Size > 0 {
		if err := store.EnablePingBatching(cfg.Ingestion, registry.IngestionObserver()); err != nil {
			store.Close()
			return nil, fmt.Errorf("initialize ping batching: %w", err)
		}
	}

	return &Infrastructure{
		deliveryWorkers: cfg.DeliveryWorkers,
		roles:           slices.Clone(cfg.Roles),
		store:           store,
		statusReader:    store.StatusReader(),
		icons:           catalog,
		presets:         notificationPresets,
		metrics:         registry,
		notifications:   sender,
	}, nil
}

// configureRoleStore applies worker settings and initializes housekeeping only for its owning role.
func configureRoleStore(ctx context.Context, store *postgres.Store, schedulerBatchSize int, maintenanceRole, serverRole bool) error {
	if err := store.SetSchedulerBatchSize(schedulerBatchSize); err != nil {
		return fmt.Errorf("initialize scheduler: %w", err)
	}

	if serverRole && !maintenanceRole {
		return store.LoadPingHistoryPolicy(ctx)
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
func (i *Infrastructure) Close() {
	if i.store != nil {
		i.store.Close()
		return
	}
	i.statusReader.Close()
}

// newStatusInfrastructure avoids migrations, credential handling and notification setup.
func newStatusInfrastructure(ctx context.Context, cfg cli.Flags, version string) (*Infrastructure, error) {
	db := cfg.Database
	reader, err := postgres.OpenStatus(ctx, db.URL.Reveal(), db.MaxConns, db.MinIdleConns)
	if err != nil {
		return nil, fmt.Errorf("open status projections: %w", err)
	}

	registry := metrics.NewRegistry(cfg.Metrics, version, nil)
	registry.RegisterInstance(cfg.Roles.Names())
	return &Infrastructure{
		roles:        slices.Clone(cfg.Roles),
		statusReader: reader,
		metrics:      registry,
	}, nil
}
