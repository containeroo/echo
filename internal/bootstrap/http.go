package bootstrap

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"

	"github.com/containeroo/httpkit/grace"
	kitserver "github.com/containeroo/httpkit/server"

	"github.com/containeroo/echo/internal/cli"
	"github.com/containeroo/echo/internal/http/server"
	"github.com/containeroo/echo/internal/notification"
	"github.com/containeroo/echo/internal/role"
	"github.com/containeroo/echo/internal/signal"
)

const (
	// maxHeaderValueCount defines the max header value count.
	maxHeaderValueCount = 100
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

	if !cfg.Roles.Any(role.Server, role.Ingestion) {
		return config, nil
	}

	signals := signal.New(infrastructure.store, notification.Validate, infrastructure.metrics, infrastructure.icons)
	if !cfg.Roles.Enabled(role.Server) {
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
		RoutePrefix:     cfg.Server.RoutePrefix,
		Logger:          logger.With("component", "http"),
		AccessLog:       cfg.Logging.AccessLog,
		Ready:           infrastructure.Ready,
		MetricsEnabled:  cfg.Metrics,
		Metrics:         infrastructure.metrics,
		PingRateLimit:   cfg.PingRateLimit,
		PingConcurrency: cfg.PingConcurrency,
		Roles:           cfg.Roles,
		Status:          infrastructure.statusReader,
		StatusRateLimit: cfg.StatusRateLimit,
	}
}

// RunHTTP starts the selected listeners and shuts them down together on failure.
func RunHTTP(ctx context.Context, cfg cli.Flags, config server.Config, logger *slog.Logger) error {
	handlers := server.New(config)

	var listeners []kitserver.Listener

	add := func(name, address string, handler http.Handler) {
		listeners = append(listeners, kitserver.Listener{
			Address: address,
			Handler: handler,
			Logger:  logger.With("server", name),
			Options: []grace.Option{grace.WithMaxHeaderValueCount(maxHeaderValueCount)},
		})
	}

	if handlers.Application != nil {
		if cfg.Server.ListenAddress == "" {
			return errors.New("application listen address is required")
		}
		add("application", cfg.Server.ListenAddress, handlers.Application)
	}

	if handlers.Ingestion != nil {
		if cfg.IngestionListenAddress == nil {
			return errors.New("ingestion listen address is required")
		}
		add("ingestion", cfg.IngestionListenAddress.String(), handlers.Ingestion)
	}

	if handlers.Status != nil {
		if cfg.StatusListenAddress == nil {
			return errors.New("status listen address is required")
		}
		add("status", cfg.StatusListenAddress.String(), handlers.Status)
	}

	if cfg.Server.ManagementListenAddress != "" {
		add("management", cfg.Server.ManagementListenAddress, handlers.Management)
	}

	if len(listeners) == 0 {
		return errors.New("at least one HTTP listener is required")
	}

	return kitserver.Run(ctx, listeners...)
}
