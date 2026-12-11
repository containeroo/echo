package bootstrap

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/containeroo/echo/internal/configuration"
	"github.com/containeroo/echo/internal/notification"
	signalmodel "github.com/containeroo/echo/internal/signal"
)

// configurationTimeout bounds each reconciliation transaction, including lock acquisition.
const configurationTimeout = 60 * time.Second

// StartConfiguration applies the initial snapshot and starts a joined SIGHUP reload loop.
func (i *Infrastructure) StartConfiguration(ctx context.Context, directory string, logger *slog.Logger) (*Workers, error) {
	if directory == "" {
		return nil, nil
	}

	reload := make(chan os.Signal, 1)
	signal.Notify(reload, syscall.SIGHUP)

	apply := func(ctx context.Context) error {
		return i.applyConfiguration(ctx, directory, logger)
	}
	if err := apply(ctx); err != nil {
		signal.Stop(reload)
		return nil, fmt.Errorf("initialize resource configuration: %w", err)
	}

	reloadCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})

	go func() {
		defer close(done)
		defer signal.Stop(reload)
		runConfigurationReloads(reloadCtx, reload, apply, logger)
	}()

	return &Workers{
		cancel: cancel,
		done:   done,
	}, nil
}

// applyConfiguration loads and reconciles a new complete snapshot without logging resource values.
func (i *Infrastructure) applyConfiguration(ctx context.Context, directory string, logger *slog.Logger) error {
	cfg, err := configuration.Load(directory)
	if err != nil {
		return err
	}

	validator := signalmodel.New(i.store, notification.Validate, nil, i.icons)
	if err := cfg.ValidateReceivers(validator.ValidateReceiverInput); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, configurationTimeout)
	defer cancel()

	result, err := i.store.ReconcileConfiguration(ctx, cfg)
	if err != nil {
		return err
	}

	logger.Info("resource configuration applied",
		"event", "configuration_applied",
		"revision", result.Revision,
		"created", result.Created,
		"updated", result.Updated,
		"unchanged", result.Unchanged,
	)

	return nil
}

// runConfigurationReloads processes reload requests serially and keeps serving after a rejected snapshot.
func runConfigurationReloads(ctx context.Context, reload <-chan os.Signal, apply func(context.Context) error, logger *slog.Logger) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-reload:
			if ctx.Err() != nil {
				return
			}

			if err := apply(ctx); err != nil && ctx.Err() == nil {
				logger.Error("resource configuration reload rejected; previous configuration retained",
					"event", "configuration_reload_failed",
					"error", err,
				)
			}
		}
	}
}
