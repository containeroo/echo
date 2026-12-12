package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"slices"

	appkitconfig "github.com/containeroo/appkit/config"
	appkithttpserver "github.com/containeroo/appkit/httpserver"

	"github.com/containeroo/echo/internal/cli"
	"github.com/containeroo/echo/internal/http/endpoint"
	"github.com/containeroo/echo/internal/http/server"
	"github.com/containeroo/echo/internal/notification"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/signal"
	presets "github.com/containeroo/echo/templates"
	themes "github.com/containeroo/themekit"
)

// newBrowserHTTPConfig loads presentation assets and configures browser and API routes.
func newBrowserHTTPConfig(
	assets fs.FS,
	cfg cli.Flags,
	infrastructure *Infrastructure,
	application *Application,
	logger *slog.Logger,
	version string,
) (server.Config, error) {
	palettes, err := themes.Load(themes.Files, cfg.ThemeDirectory)
	if err != nil {
		return server.Config{}, fmt.Errorf("load themes: %w", err)
	}

	pages, err := endpoint.NewPages(endpoint.PagesConfig{
		Assets:    assets,
		Prefix:    cfg.Server.RoutePrefix,
		PublicURL: cfg.Server.PublicURL,
		Mode:      application.identity.Mode(),
		Logger:    logger.With("component", "pages"),
		Store:     infrastructure.store,
		Groups:    infrastructure.store,
		Secrets:   infrastructure.store,
		Themes:    palettes,
		Presets:   infrastructure.presets,
		Icons:     infrastructure.icons,
		Version:   version,
	})
	if err != nil {
		return server.Config{}, fmt.Errorf("parse UI templates: %w", err)
	}

	static, err := fs.Sub(assets, "static")
	if err != nil {
		return server.Config{}, fmt.Errorf("configure static files: %w", err)
	}

	sendTest := infrastructure.metrics.InstrumentTestSender(infrastructure.notifications.SendTest)

	config := newHTTPConfig(cfg, infrastructure, logger)
	config.PublicURL = cfg.Server.PublicURL
	config.Static = static
	config.Pages = pages
	config.Identity = application.identity
	config.Signals = application.signals
	config.ReceiverIcons = infrastructure.store
	config.Maintenance = infrastructure.store
	config.Groups = infrastructure.store
	config.Secrets = infrastructure.store
	config.Tokens = infrastructure.store
	config.TestReceiver = func(ctx context.Context, id string, kind signal.EventKind) error {
		err := application.signals.TestReceiver(ctx, id, func(ctx context.Context, receiver signal.Receiver) error {
			return sendTest(ctx, receiver, kind)
		})
		if errors.Is(err, secret.ErrUnavailable) {
			logger.WarnContext(ctx, "receiver test failed",
				"event", "receiver_test_failed",
				"receiver_id", id,
				"notification_event", kind,
				"reason", "secret_unavailable",
			)
		}
		return err
	}

	return config, nil
}

// PrepareHTTP initializes only the dependencies required by the selected HTTP roles.
func PrepareHTTP(
	ctx context.Context,
	cfg cli.Flags,
	infrastructure *Infrastructure,
	assets fs.FS,
	logger *slog.Logger,
	version string,
) (server.Config, *Workers, error) {
	if !slices.Contains(cfg.Roles, cli.RoleServer) {
		config := newHTTPConfig(cfg, infrastructure, logger)
		if !config.DisableIngestion {
			config.Signals = signal.New(infrastructure.store, notification.Validate, infrastructure.metrics, infrastructure.icons)
		}
		return config, nil, nil
	}

	worker, err := infrastructure.StartConfiguration(ctx, cfg.ConfigDirectory, logger.With("component", "configuration"))
	if err != nil {
		return server.Config{}, nil, err
	}

	application, err := NewApplication(ctx, cfg, infrastructure, logger)
	if err != nil {
		worker.Close()
		return server.Config{}, nil, fmt.Errorf("initialize application: %w", err)
	}

	config, err := newBrowserHTTPConfig(assets, cfg, infrastructure, application, logger, version)
	if err != nil {
		worker.Close()
		return server.Config{}, nil, fmt.Errorf("configure HTTP adapter: %w", err)
	}
	return config, worker, nil
}

// newHTTPConfig supplies the shared HTTP settings without initializing browser dependencies.
func newHTTPConfig(cfg cli.Flags, infrastructure *Infrastructure, logger *slog.Logger) server.Config {
	return server.Config{
		RoutePrefix:      cfg.Server.RoutePrefix,
		Logger:           logger.With("component", "http"),
		AccessLog:        cfg.Logging.AccessLog,
		Ready:            infrastructure.Ready,
		MetricsEnabled:   cfg.Metrics,
		Metrics:          infrastructure.metrics,
		PingRateLimit:    cfg.PingRateLimit,
		PingConcurrency:  cfg.PingConcurrency,
		DisableServer:    !slices.Contains(cfg.Roles, cli.RoleServer),
		DisableIngestion: !slices.Contains(cfg.Roles, cli.RoleIngestion),
	}
}

// RunHTTP serves the selected application and management handlers through AppKit.
func RunHTTP(ctx context.Context, cfg appkitconfig.Server, config server.Config, logger *slog.Logger) error {
	handlers := server.New(config)
	if handlers.Application == nil {
		cfg.ListenAddress = ""
	}

	return appkithttpserver.Run(
		ctx,
		cfg.ListenAddress,
		cfg.ManagementListenAddress,
		handlers,
		logger.With("server", "application"),
		logger.With("server", "management"),
	)
}

// loadNotificationPresets loads and validates deployment-managed notification templates.
func loadNotificationPresets(directories []string) (presets.Catalog, error) {
	catalog, err := presets.Load(directories)
	if err != nil {
		return nil, fmt.Errorf("load notification templates: %w", err)
	}

	for kind, entries := range catalog {
		for _, preset := range entries {
			if err := notification.ValidatePresetTemplates(signal.ReceiverKind(kind), preset); err != nil {
				return nil, fmt.Errorf("parse notification preset %s/%s: %w", kind, preset.ID, err)
			}
		}
	}
	return catalog, nil
}
