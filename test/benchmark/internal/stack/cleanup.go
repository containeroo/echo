package stack

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/internal/docker"
)

const (
	// cleanupTimeout defines the cleanup timeout.
	cleanupTimeout = 2 * time.Minute
)

// Cleanup removes only generated resources and preserves the measurement error.
func (h *Stack) Cleanup(cause error) error {
	ctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
	defer cancel()

	exists := docker.Run(ctx, nil, nil, io.Discard, io.Discard, "container", "inspect", h.Postgres) == nil
	if cause != nil {
		h.failureLogs(ctx, exists)
	}

	h.removeClients(ctx)

	logErr := h.savePlans(ctx, exists)

	h.cleanupPostgres(ctx, cause == nil && logErr == nil && h.settings.KeepDatabase)

	_ = quietDocker(ctx, "network", "rm", h.Name)
	_ = quietDocker(ctx, "image", "rm", h.image)

	err := errors.Join(logErr, os.RemoveAll(h.workDir))

	return err
}

// quietDocker is used for best-effort cleanup of resources that may never have been created.
func quietDocker(ctx context.Context, args ...string) error {
	return docker.Run(ctx, nil, nil, io.Discard, io.Discard, args...)
}

// failureLogs captures tail diagnostics only for allocated containers.
func (h *Stack) failureLogs(ctx context.Context, exists bool) {
	for _, app := range h.apps {
		_ = docker.Stream(ctx, "logs", "--tail", "40", app)
	}

	if exists {
		_ = docker.Stream(ctx, "logs", "--tail", "20", h.Postgres)
	}
}

// removeClients disposes of the worker and all attempted Echo processes.
func (h *Stack) removeClients(ctx context.Context) {
	if h.settings.Location == config.ClientDocker {
		_ = quietDocker(ctx, "rm", "-fv", h.ClientContainer)
		_ = quietDocker(ctx, "image", "rm", h.ClientImage)
	}

	for _, app := range h.apps {
		_ = quietDocker(ctx, "rm", "-fv", app)
	}
}

// savePlans retains sampled PostgreSQL logs even when measurement fails.
func (h *Stack) savePlans(ctx context.Context, exists bool) error {
	if !h.settings.Explain || !exists {
		return nil
	}

	path := filepath.Join(h.workDir, "postgres.log")

	file, err := os.Create(path)
	if err != nil {
		return err
	}

	err = docker.Run(ctx, nil, nil, file, file, "logs", "--timestamps", h.Postgres)

	if err := errors.Join(err, file.Close()); err != nil {
		return fmt.Errorf("unable to collect PostgreSQL execution plans: %w", err)
	}

	destination := filepath.Join(h.settings.Results, h.settings.Output+".postgres.log")

	// Results may live on a different filesystem than the temporary fixture.
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	if err := os.WriteFile(destination, data, 0o600); err != nil {
		return err
	}

	fmt.Printf("\nPostgreSQL execution plans: %s\n", destination)

	return nil
}

// cleanupPostgres retains a verified fixture only when explicitly requested.
func (h *Stack) cleanupPostgres(ctx context.Context, retain bool) {
	if !retain {
		_ = quietDocker(ctx, "rm", "-fv", h.Postgres)
		return
	}

	_ = quietDocker(ctx, "network", "disconnect", h.Name, h.Postgres)
	fmt.Printf("\nRetained benchmark database: %s\nInspect: docker exec -it %s psql -X -U postgres -d postgres\nCleanup: docker rm -fv %s\n", h.Postgres, h.Postgres, h.Postgres)
}
