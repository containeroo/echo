package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"

	"github.com/containeroo/echo/internal/cli"
	"github.com/containeroo/echo/internal/http/endpoint"
	"github.com/containeroo/echo/internal/http/server"
	"github.com/containeroo/echo/internal/notification"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/signal"
	presets "github.com/containeroo/echo/templates"
	themes "github.com/containeroo/themekit"
)

// NewHTTPConfig loads presentation assets and configures the HTTP handlers.
func NewHTTPConfig(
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

	notificationPresets, err := loadNotificationPresets(cfg.TemplateDirectories)
	if err != nil {
		return server.Config{}, err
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
		Presets:   notificationPresets,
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

	return server.Config{
		RoutePrefix:    cfg.Server.RoutePrefix,
		PublicURL:      cfg.Server.PublicURL,
		Static:         static,
		Pages:          pages,
		Logger:         logger.With("component", "http"),
		AccessLog:      cfg.Logging.AccessLog,
		Ready:          infrastructure.store.PingDatabase,
		MetricsEnabled: cfg.Metrics,
		Metrics:        infrastructure.metrics,
		Identity:       application.identity,
		Signals:        application.signals,
		ReceiverIcons:  infrastructure.store,
		Maintenance:    infrastructure.store,
		Groups:         infrastructure.store,
		Secrets:        infrastructure.store,
		Tokens:         infrastructure.store,
		TestReceiver: func(ctx context.Context, id string, kind signal.EventKind) error {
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
		},
	}, nil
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
