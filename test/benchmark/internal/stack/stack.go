package stack

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/internal/docker"
)

const (
	// startupTimeout defines the startup timeout.
	startupTimeout = 60 * time.Second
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

// startPostgres starts the disposable database and installs diagnostics before application connections.
func (h *Stack) startPostgres(ctx context.Context) error {
	args := newDockerArguments(h.Postgres, h.Name)
	args.option("--network-alias", "postgres")
	args.option("--cpus", h.settings.PostgresCPUs)
	args.option("--memory", h.settings.PostgresMemory)
	if h.settings.Diagnostics {
		args = append(args, "--cgroupns=private")
	}

	args.env("POSTGRES_PASSWORD", "test")
	args = append(args, h.settings.PostgresImage, "postgres")
	args = append(args, h.postgresArguments()...)

	if err := docker.Run(ctx, nil, nil, io.Discard, os.Stderr, args...); err != nil {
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
	if h.settings.Layout == config.LayoutCombined {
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

// startReplica starts one process, waits for readiness and records matching endpoints.
func (h *Stack) startReplica(ctx context.Context, replica int, token, key string) error {
	app := fmt.Sprintf("%s-app-%d", h.Name, replica)
	h.apps = append(h.apps, app)

	role := h.role(replica)
	profile := h.settings.Profile != config.ProfileOff && replica == 1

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
	ctx, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()

	return docker.Wait(ctx, time.Second, func(ctx context.Context) bool {
		data, err := exec.CommandContext(ctx, "curl", "--fail", "--silent", "--max-time", "2", url).Output()
		return err == nil && (accept == nil || accept(string(data)))
	})
}

// WaitLeader requires an elected scheduler before admitting measured work.
func (h *Stack) WaitLeader(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, startupTimeout)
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
