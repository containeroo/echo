package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/containeroo/echo/test/internal/docker"
)

// harness owns one isolated benchmark's generated names, endpoints and configuration.
type harness struct {
	// settings is validated before any resources are allocated.
	settings
	// workdir contains transient binaries and the seeded UUID list.
	workdir string
	// name identifies the isolated Docker network and resource prefix.
	name string
	// postgres identifies the database container.
	postgres string
	// image and clientImage are unique locally built images.
	image, clientImage string
	// clientContainer names the Docker-native load worker.
	clientContainer string
	// apps tracks every attempted application container for cleanup.
	apps []string
	// bases, metrics, containers correspond to ingestion listeners.
	bases, metrics, containers []string
	// observerMetrics and observerContainers describe non-ingestion processes.
	observerMetrics, observerContainers []string
	// allMetrics includes every replica for scheduler readiness.
	allMetrics []string
	// profileToken and profileURL identify the private profiling endpoint.
	profileToken, profileURL string
	// revision is the verified source revision and dirty marker.
	revision string
}

// run allocates temporary ownership, checks source integrity and runs the fixture phases.
func run(ctx context.Context, s settings) (err error) {
	ctx, cancel := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()

	if err := os.MkdirAll(s.results, 0o755); err != nil {
		return err
	}

	directory, err := os.MkdirTemp("", "echo-benchmark.")
	if err != nil {
		return err
	}

	name := filepath.Base(directory)
	if s.output == "" {
		s.output = name + ".json"
	}

	h := harness{
		settings:        s,
		workdir:         directory,
		name:            name,
		postgres:        name + "-postgres",
		image:           "echo-benchmark:" + name,
		clientImage:     "echo-benchmark-client:" + name,
		clientContainer: name + "-client",
	}
	defer func() { err = errors.Join(err, h.cleanup(err)) }()

	before, err := captureSource(ctx)
	if err != nil {
		return fmt.Errorf("Unable to capture checkout state before building benchmark binaries: %w", err)
	}

	h.revision = before.revision

	if before.dirty {
		h.revision += "-dirty"
	}

	h.progress("Starting: " + h.output)
	if err := h.build(ctx); err != nil {
		return err
	}

	after, err := captureSource(ctx)
	if err != nil {
		return fmt.Errorf("Unable to capture checkout state after building benchmark binaries: %w", err)
	}

	if err := compareSource(before, after); err != nil {
		return err
	}

	h.progress("Starting PostgreSQL and Echo")
	if err := h.start(ctx); err != nil {
		return err
	}

	h.progress("Preparing benchmark fixture")
	if err := h.seed(ctx); err != nil {
		return err
	}

	if err := h.waitLeader(ctx); err != nil {
		return err
	}

	h.progress(fmt.Sprintf("Running: %s (warmup %s, measurement %s)", h.output, h.warmup, h.duration))

	return h.measure(ctx)
}

// progress prints suite status only when the caller requested round labels.
func (h harness) progress(message string) {
	if h.round != "" {
		fmt.Printf("[Round %s] %s\n", h.round, message)
	}
}

// build builds the current host measurement binary and isolated images under the checkout guard.
func (h *harness) build(ctx context.Context) error {
	fmt.Println("Building benchmark client and current Echo source")

	command := exec.CommandContext(ctx, "go", "build", "-o", filepath.Join(h.workdir, "echo-benchmark"), "./test/benchmark/cmd")
	command.Stdout, command.Stderr = os.Stdout, os.Stderr

	if err := command.Run(); err != nil {
		return err
	}

	args := []string{"build"}
	if h.profile != "off" {
		args = append(args, "--file", "test/profile/Dockerfile")
		token, err := credential(ctx, "-hex", "32")
		if err != nil {
			return err
		}
		h.profileToken = token
	}

	if err := docker.Stream(ctx, append(args, "--tag", h.image, ".")...); err != nil {
		return err
	}

	if h.location == "docker" {
		if err := docker.Stream(ctx, "build", "--file", "test/benchmark/Dockerfile", "--tag", h.clientImage, "."); err != nil {
			return err
		}
	}

	return docker.Run(ctx, nil, nil, io.Discard, os.Stderr, "network", "create", h.name)
}

// credential obtains disposable credentials without logging their contents.
func credential(ctx context.Context, args ...string) (string, error) {
	data, err := exec.CommandContext(ctx, "openssl", append([]string{"rand"}, args...)...).Output()
	return strings.TrimSpace(string(data)), err
}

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

	if cause == nil && logErr == nil && h.keepDatabase {
		_ = quietDocker(ctx, "network", "disconnect", h.name, h.postgres)
		fmt.Printf("\nRetained benchmark database: %s\nInspect: docker exec -it %s psql -X -U postgres -d postgres\nCleanup: docker rm -fv %s\n", h.postgres, h.postgres, h.postgres)
	} else {
		_ = quietDocker(ctx, "rm", "-fv", h.postgres)
	}
	_ = quietDocker(ctx, "network", "rm", h.name)
	_ = quietDocker(ctx, "image", "rm", h.image)

	err := errors.Join(logErr, os.RemoveAll(h.workdir))
	if cause == nil && err == nil {
		h.progress("Completed: " + h.output)
	} else {
		h.progress(fmt.Sprintf("Failed (exit %d): %s", exitCode(errors.Join(cause, err)), h.output))
	}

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
		return fmt.Errorf("Unable to collect PostgreSQL execution plans: %w", err)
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
