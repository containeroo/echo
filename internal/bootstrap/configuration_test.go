package bootstrap

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/cli"
	"github.com/containeroo/echo/internal/role"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConfigurationReloads(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	requests := make(chan os.Signal, 1)
	applied := make(chan int, 2)
	done := make(chan struct{})
	calls := 0
	go func() {
		defer close(done)
		runConfigurationReloads(ctx, requests, func(context.Context) error {
			calls++
			applied <- calls
			if calls == 1 {
				return errors.New("invalid configuration")
			}
			return nil
		}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	}()
	requests <- syscall.SIGHUP
	select {
	case n := <-applied:
		require.Equal(t, 1, n)
	case <-ctx.Done():
		t.Fatal("first reload did not run")
	}
	requests <- syscall.SIGHUP
	select {
	case n := <-applied:
		require.Equal(t, 2, n)
	case <-ctx.Done():
		t.Fatal("failed reload stopped the loop")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("reload loop did not stop")
	}
}

func TestStartConfigurationDisabled(t *testing.T) {
	t.Parallel()

	worker, err := (&Infrastructure{}).StartConfiguration(t.Context(), cli.Flags{Roles: role.Set{role.Server}}, nil)
	require.NoError(t, err)
	require.Nil(t, worker)

	assert.NotPanics(t, worker.Close)
}

func TestConfigurationSkippedWithoutServer(t *testing.T) {
	t.Parallel()
	worker, err := (&Infrastructure{}).StartConfiguration(t.Context(), cli.Flags{
		Roles:           role.Set{role.Ingestion},
		ConfigDirectory: "/nonexistent/configuration",
	}, nil)
	require.NoError(t, err)
	require.Nil(t, worker)
}
