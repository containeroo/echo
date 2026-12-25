package stack

import (
	"context"
	"fmt"
	"github.com/containeroo/echo/test/internal/docker"
	"io"
	"os"
)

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
