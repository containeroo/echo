package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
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

	if err := h.buildVerified(ctx); err != nil {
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
