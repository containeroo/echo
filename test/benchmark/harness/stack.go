package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/containeroo/echo/test/internal/docker"
)

// start provisions PostgreSQL before starting role-specific Echo replicas.
func (h *harness) start(ctx context.Context) error {
	if err := h.startPostgres(ctx); err != nil {
		return err
	}

	token, err := credential(ctx, "-hex", "32")
	if err != nil {
		return err
	}

	key, err := credential(ctx, "-base64", "24")
	if err != nil {
		return err
	}

	for replica := 1; replica <= h.replicas; replica++ {
		if err := h.startReplica(ctx, replica, token, key); err != nil {
			return err
		}
	}

	return nil
}

// postgresArguments constructs only explicitly supported durability-preserving overrides.
func (h harness) postgresArguments() []string {
	var args, libraries []string
	options := []struct{ name, value string }{
		{"wal_compression", h.walCompression},
		{"max_wal_size", h.maxWAL},
		{"checkpoint_timeout", h.checkpoint},
	}
	for _, option := range options {
		if option.value != "" {
			args = append(args, "-c", option.name+"="+option.value)
		}
	}

	if h.diagnostics {
		libraries = append(libraries, "pg_stat_statements")
		args = append(args, "-c", "track_wal_io_timing=on")
	}

	if h.explain {
		libraries = append(libraries, "auto_explain")
		explainArgs := []string{
			"-c", "auto_explain.log_min_duration=0",
			"-c", "auto_explain.log_analyze=on",
			"-c", "auto_explain.log_buffers=on",
			"-c", "auto_explain.log_timing=off",
			"-c", "auto_explain.sample_rate=" + h.explainRate,
			"-c", "auto_explain.log_parameter_max_length=0",
			"-c", "log_autovacuum_min_duration=0",
		}
		args = append(args, explainArgs...)
	}
	if len(libraries) > 0 {
		args = append(args, "-c", "shared_preload_libraries="+strings.Join(libraries, ","))
	}
	return args
}

// startPostgres starts the disposable database and installs diagnostics before application connections.
func (h harness) startPostgres(ctx context.Context) error {
	args := []string{
		"run",
		"--detach",
		"--name", h.postgres,
		"--network", h.name,
		"--network-alias", "postgres",
	}
	if h.diagnostics {
		args = append(args, "--cgroupns=private")
	}

	args = append(args, "--env", "POSTGRES_PASSWORD=test", h.postgresImage, "postgres")

	if err := docker.Run(ctx, nil, nil, io.Discard, os.Stderr, append(args, h.postgresArguments()...)...); err != nil {
		return err
	}

	if err := docker.WaitPostgres(ctx, h.postgres, "postgres", "postgres"); err != nil {
		return fmt.Errorf("wait for PostgreSQL readiness: %w", err)
	}

	if h.diagnostics {
		return docker.SQL(ctx, h.postgres, "postgres", "postgres", nil, os.Stdout, "-c", "CREATE EXTENSION IF NOT EXISTS pg_stat_statements")
	}

	return nil
}

// role chooses the exact topology used by the historical benchmark presets.
func (h harness) role(replica int) string {
	if h.layout == "combined" {
		return "server,ingestion,scheduler,dispatcher,maintenance"
	}

	if replica == h.replicas-1 {
		return "server"
	}

	if replica == h.replicas {
		return "scheduler,dispatcher,maintenance"
	}

	return "ingestion"
}

// replicaArguments applies per-process budgets and ingestion settings to one container.
func (h harness) replicaArguments(app, role, token, key string, profile bool) []string {
	args := []string{
		"run",
		"--detach",
		"--name", app,
		"--network", h.name,
	}
	if h.cpus != "" {
		args = append(args, "--cpus", h.cpus)
	}

	if h.memory != "" {
		args = append(args, "--memory", h.memory)
	}

	if profile {
		profileArgs := []string{
			"--publish", "127.0.0.1::6060",
			"--env", "ECHO_PROFILE__LISTEN_ADDRESS=0.0.0.0:6060",
			"--env", "ECHO_PROFILE__MODE=" + h.profile,
			"--env", "ECHO_PROFILE__TOKEN=" + h.profileToken,
		}
		args = append(args, profileArgs...)
	}

	maintenance := "8760h"
	if h.pingLimit > 0 {
		maintenance = "1m"
	}

	return append(args,
		"--publish", "127.0.0.1::8082",
		"--publish", "127.0.0.1::8081",
		"--env", "ECHO__DATABASE_URL=postgres://postgres:test@postgres:5432/postgres?sslmode=disable",
		"--env", "ECHO__DATABASE_MAX_CONNS="+strconv.Itoa(h.connections/h.replicas),
		"--env", "ECHO__SETUP_TOKEN="+token,
		"--env", "ECHO__RECEIVER_ENCRYPTION_KEY="+key,
		"--env", "ECHO__METRICS=true",
		"--env", "ECHO__MAINTENANCE_INTERVAL="+maintenance,
		"--env", "ECHO__PING_HISTORY_LIMIT="+strconv.Itoa(h.pingLimit),
		"--env", "ECHO__INGESTION_BATCH_SIZE="+strconv.Itoa(h.batchSize),
		"--env", "ECHO__INGESTION_BATCH_DELAY="+h.batchDelay,
		"--env", "ECHO__INGESTION_WORKERS="+strconv.Itoa(h.workers),
		"--env", "ECHO__INGESTION_QUEUE_SIZE="+strconv.Itoa(h.queueSize),
		"--env", "ECHO__SCHEDULER_BATCH_SIZE="+strconv.Itoa(h.schedulerBatchSize),
		"--env", "ECHO__ROLES="+role,
		h.image,
	)
}

// startReplica starts one process, waits for readiness and records matching endpoints.
func (h *harness) startReplica(ctx context.Context, replica int, token, key string) error {
	app := fmt.Sprintf("%s-app-%d", h.name, replica)
	h.apps = append(h.apps, app)

	role := h.role(replica)
	profile := h.profile != "off" && replica == 1

	if err := docker.Run(ctx, nil, nil, io.Discard, os.Stderr, h.replicaArguments(app, role, token, key, profile)...); err != nil {
		return err
	}

	ingestion, err := docker.PublishedAddress(ctx, app, 8082)
	if err != nil {
		return err
	}

	management, err := docker.PublishedAddress(ctx, app, 8081)
	if err != nil {
		return err
	}

	if profile {
		address, err := docker.PublishedAddress(ctx, app, 6060)
		if err != nil {
			return err
		}

		h.profileURL = "http://" + address
	}

	if err := waitURL(ctx, "http://"+management+"/readyz", nil); err != nil {
		return fmt.Errorf("wait for Echo readiness: %w", err)
	}

	metrics := "http://" + management + "/metrics"

	h.allMetrics = append(h.allMetrics, metrics)

	if role == "server" || role == "scheduler,dispatcher,maintenance" {
		h.observerMetrics = append(h.observerMetrics, metrics)
		h.observerContainers = append(h.observerContainers, app)
		return nil
	}

	h.bases = append(h.bases, "http://"+ingestion)
	h.metrics = append(h.metrics, metrics)
	h.containers = append(h.containers, app)

	return nil
}

// waitURL retries a bounded HTTP probe, retaining the existing curl-based mock boundary.
func waitURL(ctx context.Context, url string, accept func(string) bool) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	return docker.Wait(ctx, time.Second, func(ctx context.Context) bool {
		data, err := exec.CommandContext(ctx, "curl", "--fail", "--silent", "--max-time", "2", url).Output()
		return err == nil && (accept == nil || accept(string(data)))
	})
}

// waitLeader requires an elected scheduler before admitting measured work.
func (h harness) waitLeader(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	return docker.Wait(ctx, time.Second, func(ctx context.Context) bool {
		for _, url := range h.allMetrics {
			data, err := exec.CommandContext(ctx, "curl", "--fail", "--silent", "--max-time", "5", url).Output()
			if err == nil && hasLeader(string(data)) {
				return true
			}
		}
		return false
	})
}

// hasLeader checks the exact Prometheus sample, not an arbitrary substring.
func hasLeader(body string) bool {
	for line := range strings.SplitSeq(body, "\n") {
		if line == "echo_worker_leader 1" {
			return true
		}
	}

	return false
}
