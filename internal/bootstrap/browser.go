package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"

	"github.com/containeroo/echo/internal/cli"
	"github.com/containeroo/echo/internal/http/auth"
	frontendendpoint "github.com/containeroo/echo/internal/http/endpoint/frontend"
	"github.com/containeroo/echo/internal/http/server"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/internal/system"
	themes "github.com/containeroo/themekit"
)

// newBrowserHTTPConfig loads presentation assets and configures browser and API routes.
func newBrowserHTTPConfig(
	config server.Config,
	assets fs.FS,
	cfg cli.Flags,
	infrastructure *Infrastructure,
	identity *auth.Service,
	signals *signal.Service,
	logger *slog.Logger,
	version string,
) (server.Config, error) {
	palettes, err := themes.Load(themes.Files, cfg.ThemeDirectory)
	if err != nil {
		return server.Config{}, fmt.Errorf("load themes: %w", err)
	}

	pages, err := frontendendpoint.NewPages(frontendendpoint.PagesConfig{
		Assets:             assets,
		Prefix:             cfg.Server.RoutePrefix,
		PingHistoryLimit:   infrastructure.store.PingHistoryLimit(),
		PublicURL:          cfg.Server.PublicURL,
		IngestionPublicURL: cfg.IngestionPublicURL,
		StatusPublicURL:    cfg.StatusPublicURL,
		Publisher:          infrastructure.store,
		StatusReader:       infrastructure.statusReader,
		Mode:               identity.Mode(),
		Logger:             logger.With("component", "pages"),
		Store:              infrastructure.store,
		Groups:             infrastructure.store,
		Secrets:            infrastructure.store,
		Themes:             palettes,
		Presets:            infrastructure.presets,
		Icons:              infrastructure.icons,
		Version:            version,
		SystemDashboard:    cfg.SystemDashboard,
	})
	if err != nil {
		return server.Config{}, fmt.Errorf("parse UI templates: %w", err)
	}

	static, err := fs.Sub(assets, "static")
	if err != nil {
		return server.Config{}, fmt.Errorf("configure static files: %w", err)
	}

	sendTest := infrastructure.metrics.InstrumentTestSender(infrastructure.notifications.SendTest)

	if cfg.SystemDashboard {
		config.System, err = system.New(cfg.SystemTargets, infrastructure.metrics.InstanceGatherer(), infrastructure.store.OperationalSnapshot)
		if err != nil {
			return server.Config{}, err
		}
	}

	config.PublicURL = cfg.Server.PublicURL
	config.Static = static
	config.Pages = pages
	config.Identity = identity
	config.Signals = signals
	config.ReceiverIcons = infrastructure.store
	config.Maintenance = infrastructure.store
	config.Groups = infrastructure.store
	config.Secrets = infrastructure.store
	config.Tokens = infrastructure.store
	config.TestReceiver = func(ctx context.Context, id string, kind signal.EventKind) error {
		err := signals.TestReceiver(ctx, id, func(ctx context.Context, receiver signal.Receiver) error {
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
