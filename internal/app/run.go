// Package app runs Echo.
package app

import (
	"context"
	"fmt"
	"io"
	"io/fs"

	appkitlogging "github.com/containeroo/appkit/logging"
	"github.com/containeroo/httpkit/grace"
	"github.com/containeroo/tinyflags"

	"github.com/containeroo/echo/internal/bootstrap"
	"github.com/containeroo/echo/internal/cli"
)

// Run parses flags, initializes the application, and serves the selected components.
func Run(ctx context.Context, args []string, assets fs.FS, version string, stdout, stderr io.Writer) error {
	flags, err := cli.Parse(args, version)
	if err != nil {
		if tinyflags.IsHelpRequested(err) || tinyflags.IsVersionRequested(err) {
			_, _ = fmt.Fprint(stdout, err.Error())
			return nil
		}

		_, _ = fmt.Fprintln(stderr, err)
		return err
	}

	logger := appkitlogging.Setup(flags.Logging.Format, flags.Logging.Debug, stdout)
	setupLogger := logger.With("component", "setup")
	setupLogger.Info("starting Echo",
		"event", "app_starting",
		"version", version,
	)

	if len(flags.Overrides) > 0 {
		setupLogger.Info("CLI Overrides",
			"event", "cli_overrides",
			"overrides", flags.Overrides.Values(),
		)
	}

	ctx, stop := grace.SignalContext(ctx)
	defer stop()

	infrastructure, err := bootstrap.NewInfrastructure(ctx, flags, logger, version)
	if err != nil {
		setupLogger.Error("initialize infrastructure",
			"event", "infrastructure_init_failed",
			"error", err,
		)
		return err
	}
	defer infrastructure.Close()

	configurationWorker, err := infrastructure.StartConfiguration(ctx, flags, logger.With("component", "configuration"))
	if err != nil {
		setupLogger.Error("initialize resource configuration",
			"event", "configuration_init_failed",
			"error", err,
		)
		return err
	}
	defer configurationWorker.Close()

	serverConfig, err := bootstrap.NewHTTPConfig(ctx, flags, infrastructure, assets, logger, version)
	if err != nil {
		setupLogger.Error("initialize HTTP",
			"event", "http_setup_failed",
			"error", err,
		)
		return err
	}

	workers := infrastructure.StartWorkers(ctx, flags.Roles, logger)
	defer workers.Close()

	if err := bootstrap.RunHTTP(ctx, flags.Server, serverConfig, logger); err != nil {
		setupLogger.Error("run server error",
			"event", "server_run_failed",
			"error", err,
		)
		return err
	}

	return nil
}
