package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/containeroo/echo/test/internal/docker"
)

// cleanup removes only generated resources and preserves the measurement error.
func (h harness) cleanup(cause error) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	exists := docker.Run(ctx, nil, nil, io.Discard, io.Discard, "container", "inspect", h.postgres) == nil
	if cause != nil {
		h.failureLogs(ctx, exists)
	}

	h.removeClients(ctx)

	logErr := h.savePlans(ctx, exists)

	h.cleanupPostgres(ctx, cause == nil && logErr == nil && h.keepDatabase)

	_ = quietDocker(ctx, "network", "rm", h.name)
	_ = quietDocker(ctx, "image", "rm", h.image)

	err := errors.Join(logErr, os.RemoveAll(h.workdir))
	h.reportCleanup(errors.Join(cause, err))

	return err
}

// quietDocker is used for best-effort cleanup of resources that may never have been created.
func quietDocker(ctx context.Context, args ...string) error {
	return docker.Run(ctx, nil, nil, io.Discard, io.Discard, args...)
}

// failureLogs captures tail diagnostics only for allocated containers.
func (h harness) failureLogs(ctx context.Context, exists bool) {
	for _, app := range h.apps {
		_ = docker.Stream(ctx, "logs", "--tail", "40", app)
	}

	if exists {
		_ = docker.Stream(ctx, "logs", "--tail", "20", h.postgres)
	}
}

// removeClients disposes of the worker and all attempted Echo processes.
func (h harness) removeClients(ctx context.Context) {
	if h.location == "docker" {
		_ = quietDocker(ctx, "rm", "-fv", h.clientContainer)
		_ = quietDocker(ctx, "image", "rm", h.clientImage)
	}

	for _, app := range h.apps {
		_ = quietDocker(ctx, "rm", "-fv", app)
	}
}

// savePlans retains sampled PostgreSQL logs even when measurement fails.
func (h harness) savePlans(ctx context.Context, exists bool) error {
	if !h.explain || !exists {
		return nil
	}

	path := filepath.Join(h.workdir, "postgres.log")

	file, err := os.Create(path)
	if err != nil {
		return err
	}

	err = docker.Run(ctx, nil, nil, file, file, "logs", "--timestamps", h.postgres)

	if err := errors.Join(err, file.Close()); err != nil {
		return fmt.Errorf("unable to collect PostgreSQL execution plans: %w", err)
	}

	destination := filepath.Join(h.results, h.output+".postgres.log")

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
func (h harness) cleanupPostgres(ctx context.Context, retain bool) {
	if !retain {
		_ = quietDocker(ctx, "rm", "-fv", h.postgres)
		return
	}

	_ = quietDocker(ctx, "network", "disconnect", h.name, h.postgres)
	fmt.Printf("\nRetained benchmark database: %s\nInspect: docker exec -it %s psql -X -U postgres -d postgres\nCleanup: docker rm -fv %s\n", h.postgres, h.postgres, h.postgres)
}

// reportCleanup reports the outcome of the entire benchmark, including cleanup.
func (h harness) reportCleanup(err error) {
	if err != nil {
		h.progress(fmt.Sprintf("Failed (exit %d): %s", exitCode(err), h.output))
		return
	}

	h.progress("Completed: " + h.output)
}
