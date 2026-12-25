// Package harness coordinates reproducible benchmark builds, stacks and measurements.
package harness

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/fixture"
	"github.com/containeroo/echo/test/benchmark/internal/stack"
)

// harness coordinates the isolated stack and records the verified source revision.
type harness struct {
	// settings contains the validated benchmark configuration.
	settings config.Harness
	// stack owns all generated resources and connection endpoints.
	stack *stack.Stack
	// workDir contains transient binaries and seeded IDs.
	workDir string
	// revision identifies the source used to build the images and runner.
	revision string
}

// Run allocates temporary ownership, checks source integrity and runs the fixture phases.
func Run(ctx context.Context, s config.Harness) (err error) {
	ctx, cancel := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()

	if err := os.MkdirAll(s.Results, 0o755); err != nil {
		return err
	}

	directory, err := os.MkdirTemp("", "echo-benchmark.")
	if err != nil {
		return err
	}

	if s.Output == "" {
		s.Output = filepath.Base(directory) + ".json"
	}

	h := harness{
		settings: s,
		stack:    stack.New(s, directory),
		workDir:  directory,
	}
	defer func() {
		cleanupErr := h.stack.Cleanup(err)
		err = errors.Join(err, cleanupErr)
		h.reportCleanup(err)
	}()

	return h.execute(ctx)
}

// execute runs the isolated benchmark phases after resource ownership is established.
func (h *harness) execute(ctx context.Context) error {
	h.printConfiguration()

	if err := h.buildVerified(ctx); err != nil {
		return err
	}

	h.progress("Starting PostgreSQL and Echo")

	if err := h.stack.Start(ctx); err != nil {
		return err
	}

	h.progress("Preparing benchmark fixture")

	if err := h.prepareFixture(ctx); err != nil {
		return err
	}

	h.progress(fmt.Sprintf("Running: %s (warmup %s, measurement %s)", h.settings.Output, h.settings.Warmup, h.settings.Duration))

	return h.measure(ctx)
}

// prepareFixture seeds the database and waits for the scheduler leader.
func (h *harness) prepareFixture(ctx context.Context) error {
	if err := fixture.Seed(ctx, h.settings, h.stack.Postgres, h.workDir); err != nil {
		return err
	}
	return h.stack.WaitLeader(ctx)
}

// progress prints phase status with an optional suite round label.
func (h harness) progress(message string) {
	if h.settings.Round != "" {
		fmt.Printf("[Round %s] %s\n", h.settings.Round, message)
		return
	}
	fmt.Println(message)
}
