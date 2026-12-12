package bootstrap

import (
	"context"
	"io/fs"
	"log/slog"
	"slices"

	appkitconfig "github.com/containeroo/appkit/config"
	appkithttpserver "github.com/containeroo/appkit/httpserver"

	"github.com/containeroo/echo/internal/cli"
	"github.com/containeroo/echo/internal/http/server"
	"github.com/containeroo/echo/internal/notification"
	"github.com/containeroo/echo/internal/signal"
)

// NewHTTPConfig constructs only the HTTP services required by the selected roles.
func NewHTTPConfig(
	ctx context.Context,
	cfg cli.Flags,
	infrastructure *Infrastructure,
	assets fs.FS,
	logger *slog.Logger,
	version string,
) (server.Config, error) {
	config := newHTTPConfig(cfg, infrastructure, logger)
	if config.DisableServer && config.DisableIngestion {
		return config, nil
	}

	signals := signal.New(infrastructure.store, notification.Validate, infrastructure.metrics, infrastructure.icons)
	if config.DisableServer {
		config.Signals = signals
		return config, nil
	}

	identity, err := newAuthentication(ctx, cfg, infrastructure, logger)
	if err != nil {
		return server.Config{}, err
	}
	return newBrowserHTTPConfig(config, assets, cfg, infrastructure, identity, signals, logger, version)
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
