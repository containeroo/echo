package stack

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

// Start provisions PostgreSQL before starting role-specific Echo replicas.
func (h *Stack) Start(ctx context.Context) error {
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

	for replica := 1; replica <= h.settings.Replicas; replica++ {
		if err := h.startReplica(ctx, replica, token, key); err != nil {
			return err
		}
	}

	return nil
}

// postgresArguments constructs only explicitly supported durability-preserving overrides.
func (h *Stack) postgresArguments() []string {
	var args, libraries []string
	options := []struct{ name, value string }{
		{"wal_compression", h.settings.WALCompression},
		{"max_wal_size", h.settings.MaxWAL},
		{"checkpoint_timeout", h.settings.Checkpoint},
	}
	for _, option := range options {
		if option.value != "" {
			args = append(args, "-c", option.name+"="+option.value)
		}
	}

	if h.settings.Diagnostics {
		libraries = append(libraries, "pg_stat_statements")
		args = append(args, "-c", "track_wal_io_timing=on")
	}

	if h.settings.Explain {
		libraries = append(libraries, "auto_explain")
		explainArgs := []string{
			"-c", "auto_explain.log_min_duration=0",
			"-c", "auto_explain.log_analyze=on",
			"-c", "auto_explain.log_buffers=on",
			"-c", "auto_explain.log_timing=off",
			"-c", "auto_explain.sample_rate=" + strconv.FormatFloat(h.settings.ExplainRate, 'g', -1, 64),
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
func (h *Stack) startPostgres(ctx context.Context) error {
	args := []string{
		"run",
		"--detach",
		"--name", h.Postgres,
		"--network", h.Name,
		"--network-alias", "postgres",
	}
	if h.settings.Diagnostics {
		args = append(args, "--cgroupns=private")
	}

	args = append(args, "--env", "POSTGRES_PASSWORD=test", h.settings.PostgresImage, "postgres")

	if err := docker.Run(ctx, nil, nil, io.Discard, os.Stderr, append(args, h.postgresArguments()...)...); err != nil {
		return err
	}

	if err := docker.WaitPostgres(ctx, h.Postgres, "postgres", "postgres"); err != nil {
		return fmt.Errorf("wait for PostgreSQL readiness: %w", err)
	}

	if h.settings.Diagnostics {
		return docker.SQL(ctx, h.Postgres, "postgres", "postgres", nil, os.Stdout, "-c", "CREATE EXTENSION IF NOT EXISTS pg_stat_statements")
	}

	return nil
}

// role chooses the exact topology used by the historical benchmark presets.
func (h *Stack) role(replica int) string {
	if h.settings.Layout == "combined" {
		return "server,ingestion,scheduler,dispatcher,maintenance"
	}

	if replica == h.settings.Replicas-1 {
		return "server"
	}

	if replica == h.settings.Replicas {
		return "scheduler,dispatcher,maintenance"
	}

	return "ingestion"
}

// replicaArguments applies per-process budgets and ingestion settings to one container.
func (h *Stack) replicaArguments(app, role, token, key string, profile bool) []string {
	args := []string{
		"run",
		"--detach",
		"--name", app,
		"--network", h.Name,
	}
	if h.settings.CPUs != "" {
		args = append(args, "--cpus", h.settings.CPUs)
	}

	if h.settings.Memory != "" {
		args = append(args, "--memory", h.settings.Memory)
	}

	if profile {
		profileArgs := []string{
			"--publish", "127.0.0.1::6060",
			"--env", "ECHO_PROFILE__LISTEN_ADDRESS=0.0.0.0:6060",
			"--env", "ECHO_PROFILE__MODE=" + h.settings.Profile,
			"--env", "ECHO_PROFILE__TOKEN=" + h.ProfileToken,
		}
		args = append(args, profileArgs...)
	}

	maintenance := "8760h"
	if h.settings.PingLimit > 0 {
		maintenance = "1m"
	}

	return append(args,
		"--publish", "127.0.0.1::8082",
		"--publish", "127.0.0.1::8081",
		"--env", "ECHO__DATABASE_URL=postgres://postgres:test@postgres:5432/postgres?sslmode=disable",
		"--env", "ECHO__DATABASE_MAX_CONNS="+strconv.Itoa(h.settings.Connections/h.settings.Replicas),
		"--env", "ECHO__SETUP_TOKEN="+token,
		"--env", "ECHO__RECEIVER_ENCRYPTION_KEY="+key,
		"--env", "ECHO__METRICS=true",
		"--env", "ECHO__MAINTENANCE_INTERVAL="+maintenance,
		"--env", "ECHO__PING_HISTORY_LIMIT="+strconv.Itoa(h.settings.PingLimit),
		"--env", "ECHO__INGESTION_BATCH_SIZE="+strconv.Itoa(h.settings.BatchSize),
		"--env", "ECHO__INGESTION_BATCH_DELAY="+h.settings.BatchDelay.String(),
		"--env", "ECHO__INGESTION_WORKERS="+strconv.Itoa(h.settings.Workers),
		"--env", "ECHO__INGESTION_QUEUE_SIZE="+strconv.Itoa(h.settings.QueueSize),
		"--env", "ECHO__SCHEDULER_BATCH_SIZE="+strconv.Itoa(h.settings.SchedulerBatchSize),
		"--env", "ECHO__ROLES="+role,
		h.image,
	)
}

// startReplica starts one process, waits for readiness and records matching endpoints.
func (h *Stack) startReplica(ctx context.Context, replica int, token, key string) error {
	app := fmt.Sprintf("%s-app-%d", h.Name, replica)
	h.apps = append(h.apps, app)

	role := h.role(replica)
	profile := h.settings.Profile != "off" && replica == 1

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

		h.ProfileURL = "http://" + address
	}

	if err := waitURL(ctx, "http://"+management+"/readyz", nil); err != nil {
		return fmt.Errorf("wait for Echo readiness: %w", err)
	}

	metrics := "http://" + management + "/metrics"

	h.allMetrics = append(h.allMetrics, metrics)

	if role == "server" || role == "scheduler,dispatcher,maintenance" {
		h.ObserverMetrics = append(h.ObserverMetrics, metrics)
		h.ObserverContainers = append(h.ObserverContainers, app)
		return nil
	}

	h.Bases = append(h.Bases, "http://"+ingestion)
	h.Metrics = append(h.Metrics, metrics)
	h.Containers = append(h.Containers, app)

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

// WaitLeader requires an elected scheduler before admitting measured work.
func (h *Stack) WaitLeader(ctx context.Context) error {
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
