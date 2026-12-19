package bootstrap

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	appkitconfig "github.com/containeroo/appkit/config"
	"github.com/containeroo/echo/internal/cli"
	"github.com/containeroo/echo/internal/http/server"
	"github.com/containeroo/echo/internal/role"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadNotificationPresets(t *testing.T) {
	t.Parallel()

	t.Run("embedded defaults compile", func(t *testing.T) {
		t.Parallel()

		catalog, err := loadNotificationPresets(nil)
		require.NoError(t, err)
		assert.NotEmpty(t, catalog)
	})

	t.Run("malformed custom preset fails startup", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		dir := filepath.Join(root, "webhook", "broken")
		require.NoError(t, os.MkdirAll(dir, 0700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "preset.yaml"), []byte("name: ["), 0600))
		_, err := loadNotificationPresets([]string{root})
		require.ErrorContains(t, err, "load notification templates")
	})
}

func TestHTTPRoleHandlers(t *testing.T) {
	t.Parallel()

	logger := slog.Default()

	t.Run("management only exposes unprefixed routes", func(t *testing.T) {
		t.Parallel()
		handlers := server.New(server.Config{
			RoutePrefix: "/echo",
			Logger:      logger,
			Ready:       func(context.Context) error { return nil },
		})
		assert.Nil(t, handlers.Application)
		assert.Nil(t, handlers.Status)
		assert.Nil(t, handlers.Ingestion)
		require.NotNil(t, handlers.Management)

		w := httptest.NewRecorder()
		handlers.Management.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		assert.Equal(t, http.StatusNoContent, w.Code)
		w = httptest.NewRecorder()
		handlers.Management.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/echo/healthz", nil))
		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("ingestion has independent reporting and management handlers", func(t *testing.T) {
		t.Parallel()
		handlers := server.New(server.Config{
			Roles:   role.Set{role.Ingestion},
			Logger:  logger,
			Signals: &signal.Service{},
		})
		assert.Nil(t, handlers.Application)
		assert.NotNil(t, handlers.Ingestion)
		assert.NotNil(t, handlers.Management)
	})
}

func TestStatusOnlyStartup(t *testing.T) {
	t.Parallel()

	roles := role.Set{role.Status}
	infrastructure := &Infrastructure{roles: roles}
	cfg, err := NewHTTPConfig(t.Context(), cli.Flags{Roles: roles}, infrastructure, nil, slog.Default(), "test")
	require.NoError(t, err)
	assert.Nil(t, cfg.Identity)
	assert.Nil(t, cfg.Signals)
	assert.Nil(t, cfg.Pages)
	assert.Nil(t, infrastructure.StartWorkers(t.Context(), slog.Default()))
}

func TestRunHTTP(t *testing.T) {
	t.Parallel()

	t.Run("worker without management listener does not bind application address", func(t *testing.T) {
		t.Parallel()
		err := RunHTTP(t.Context(), cli.Flags{Server: appkitconfig.Server{
			ListenAddress: "127.0.0.1:0",
		}}, server.Config{
			Logger: slog.Default(),
		}, slog.Default())
		require.ErrorContains(t, err, "at least one HTTP listener")
	})

	t.Run("ingestion requires its own address", func(t *testing.T) {
		t.Parallel()
		err := RunHTTP(t.Context(), cli.Flags{Server: appkitconfig.Server{
			ManagementListenAddress: "127.0.0.1:0",
		}}, server.Config{
			Roles:   role.Set{role.Ingestion},
			Logger:  slog.Default(),
			Signals: &signal.Service{},
		}, slog.Default())
		require.ErrorContains(t, err, "ingestion listen address")
	})
}
