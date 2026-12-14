package server

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/protocol"
)

func TestIngestionOnlyRoutes(t *testing.T) {
	t.Parallel()
	repo := &recorder{}
	handler := newApplication(Config{DisableServer: true, Logger: slog.Default(), Signals: repo})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/ping/watchdog", nil))
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "watchdog", repo.received)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestFailureRoutes(t *testing.T) {
	t.Parallel()

	t.Run("POST bypasses browser setup and forwards bearer token", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		r := httptest.NewRequest(http.MethodPost, "/hb/ping/watchdog/fail", nil)
		token := "0123456789abcdef0123456789abcdef"
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, r)

		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "OK\n", w.Body.String())
		assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		assert.Equal(t, "text/plain; charset=utf-8", w.Header().Get("Content-Type"))
		assert.Equal(t, "watchdog", repo.received)
		assert.Equal(t, protocol.RunFailure, repo.run.Action)
		assert.Equal(t, token, repo.token)
		assert.Empty(t, repo.failed)
	})

	t.Run("GET reports failure", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/hb/ping/backup/fail", nil))

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "backup", repo.received)
		assert.Equal(t, protocol.RunFailure, repo.run.Action)
		assert.Empty(t, repo.failed)
	})

	t.Run("HEAD never reports failure", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest(http.MethodHead, "/hb/ping/backup/fail", nil))

		assert.Equal(t, http.StatusMethodNotAllowed, w.Code)
		assert.Equal(t, "GET, POST", w.Header().Get("Allow"))
		assert.Empty(t, repo.failed)
	})

	t.Run("unknown signal", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		repo.err = signal.ErrUnknown
		w := httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/ping/unknown/fail", nil))

		assert.Equal(t, http.StatusNotFound, w.Code)
		assert.Equal(t, "Not found\n", w.Body.String())
	})

	t.Run("invalid credentials", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		repo.err = signal.ErrUnauthorized
		w := httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/ping/backup/fail", nil))

		assert.Equal(t, http.StatusUnauthorized, w.Code)
		assert.Contains(t, w.Header().Get("WWW-Authenticate"), "Bearer")
	})

	t.Run("storage failure", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		repo.err = context.DeadlineExceeded
		w := httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/ping/backup/fail", nil))

		assert.Equal(t, http.StatusServiceUnavailable, w.Code)
		assert.Equal(t, "Ping unavailable\n", w.Body.String())
	})
}
