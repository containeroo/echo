package server

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/echo/internal/http/auth"
	frontendendpoint "github.com/containeroo/echo/internal/http/endpoint/frontend"
	"github.com/containeroo/echo/internal/role"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/protocol"
	"github.com/containeroo/echo/web"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// freshAccounts provides a repository that still requires initial administrator setup.
type freshAccounts struct {
	// Repository supplies the unused authentication persistence methods.
	auth.Repository
}

// SetupRequired reports an uninitialized installation to route tests.
func (freshAccounts) SetupRequired(context.Context) (bool, error) {
	return true, nil
}

// recorder captures pings while forwarding other repository operations.
type recorder struct {
	// Repository supplies the unused signal persistence methods.
	signal.Operations
	received string
	failed   string
	token    string
	run      protocol.RunReport
	// err is the result returned by the ping repository.
	err error
}

func (s *recorder) Ping(_ context.Context, id, _ string) error {
	s.received = id
	return s.err
}

func (s *recorder) Fail(_ context.Context, id, token string) error {
	s.failed = id
	s.token = token
	return s.err
}

func (s *recorder) ReportExecution(_ context.Context, id, token string, report protocol.RunReport) error {
	s.received = id
	s.token = token
	s.run = report
	return s.err
}

func TestOptionalMetrics(t *testing.T) {
	t.Parallel()

	t.Run("application works without metrics", func(t *testing.T) {
		t.Parallel()

		handlers, _ := routeFixture(t)
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/hb/setup", nil)
		handlers.Application.ServeHTTP(w, r)

		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("management metrics disabled", func(t *testing.T) {
		t.Parallel()

		handlers, _ := routeFixture(t)
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/metrics", nil)
		handlers.Management.ServeHTTP(w, r)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})
}

func TestListenerIsolation(t *testing.T) {
	t.Parallel()
	t.Run("application rejects reports", func(t *testing.T) {
		t.Parallel()
		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/ping/watchdog", nil))
		assert.GreaterOrEqual(t, w.Code, 400)
		assert.Empty(t, repo.received)
	})

	t.Run("ingestion rejects setup", func(t *testing.T) {
		t.Parallel()
		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/hb/setup", nil))
		assert.Equal(t, http.StatusNotFound, w.Code)
		assert.Empty(t, repo.received)
	})

	t.Run("ingestion rejects health checks", func(t *testing.T) {
		t.Parallel()
		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		assert.Equal(t, http.StatusNotFound, w.Code)
		assert.Empty(t, repo.received)
	})

	t.Run("ingestion rejects unprefixed reports", func(t *testing.T) {
		t.Parallel()
		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ping/watchdog", nil))
		assert.Equal(t, http.StatusNotFound, w.Code)
		assert.Empty(t, repo.received)
	})
}

func TestRoutes(t *testing.T) {
	t.Parallel()

	t.Run("setup", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest("GET", "/hb/setup", nil))

		require.Equal(t, 200, w.Code)
		require.Empty(t, repo.received)
		assert.Contains(t, w.Header().Get("Content-Security-Policy"), "script-src 'self'")
		assert.Equal(t, "same-origin", w.Header().Get("Referrer-Policy"))
	})

	t.Run("dashboard redirects during setup", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest("GET", "/hb/", nil))

		require.Equal(t, 303, w.Code)
		require.Empty(t, repo.received)
	})

	t.Run("public ping bypasses browser authorization", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, httptest.NewRequest("POST", "/hb/ping/watchdog", nil))

		require.Equal(t, 200, w.Code)
		require.Equal(t, "OK\n", w.Body.String())
		require.Equal(t, "text/plain; charset=utf-8", w.Header().Get("Content-Type"))
		require.Equal(t, "watchdog", repo.received)
		assert.Equal(t, "no-referrer", w.Header().Get("Referrer-Policy"))
		assert.Equal(t, "default-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'", w.Header().Get("Content-Security-Policy"))
		assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	})

	t.Run("GET ping accepts curl default method", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/hb/ping/watchdog", nil))

		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "OK\n", w.Body.String())
		assert.Equal(t, "watchdog", repo.received)
		assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	})

	t.Run("unknown signal returns plain text", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		repo.err = signal.ErrUnknown
		w := httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/hb/ping/unknown", nil))

		require.Equal(t, http.StatusNotFound, w.Code)
		assert.Equal(t, "Not found\n", w.Body.String())
		assert.Equal(t, "text/plain; charset=utf-8", w.Header().Get("Content-Type"))
	})

	t.Run("missing slug returns plain text", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/hb/ping/", nil))

		require.Equal(t, http.StatusNotFound, w.Code)
		assert.Equal(t, "text/plain; charset=utf-8", w.Header().Get("Content-Type"))
		assert.Empty(t, repo.received)
	})

	t.Run("HEAD never records a ping", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, httptest.NewRequest(http.MethodHead, "/hb/ping/watchdog", nil))

		require.Equal(t, http.StatusMethodNotAllowed, w.Code)
		assert.Equal(t, "GET, POST", w.Header().Get("Allow"))
		assert.Empty(t, repo.received)
	})

	t.Run("unsupported method never falls through to browser", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/hb/ping/watchdog", nil))

		require.Equal(t, http.StatusMethodNotAllowed, w.Code)
		assert.Equal(t, "Method not allowed\n", w.Body.String())
		assert.Empty(t, repo.received)
	})

	t.Run("secured ping failure returns plain text", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		repo.err = signal.ErrUnauthorized
		w := httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/hb/ping/watchdog", nil))

		require.Equal(t, http.StatusUnauthorized, w.Code)
		assert.Equal(t, "Unauthorized\n", w.Body.String())
		assert.Contains(t, w.Header().Get("WWW-Authenticate"), "Bearer")
	})

	t.Run("storage failure returns plain text", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		repo.err = context.DeadlineExceeded
		w := httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/ping/watchdog", nil))

		require.Equal(t, http.StatusServiceUnavailable, w.Code)
		assert.Equal(t, "Ping unavailable\n", w.Body.String())
	})

	t.Run("cross-site group write denied", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest("POST", "/hb/groups/test/signals", nil))

		require.Equal(t, 403, w.Code)
		require.Empty(t, repo.received)
	})

	t.Run("application health unavailable", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest("GET", "/hb/healthz", nil))

		require.Equal(t, 404, w.Code)
		require.Empty(t, repo.received)
	})

	t.Run("management health", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Management.ServeHTTP(w, httptest.NewRequest("GET", "/healthz", nil))

		require.Equal(t, 204, w.Code)
		require.Empty(t, repo.received)
	})

	t.Run("management prefix unavailable", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Management.ServeHTTP(w, httptest.NewRequest("GET", "/hb/healthz", nil))

		require.Equal(t, 404, w.Code)
		require.Empty(t, repo.received)
	})
}

// routeFixture constructs all listeners and their request recorder.
func routeFixture(t *testing.T) (Handlers, *recorder) {
	t.Helper()

	return routeFixtureWithLogging(t, slog.Default(), false)
}

// routeFixtureWithLogging constructs the listeners with explicit access log settings.
func routeFixtureWithLogging(t *testing.T, logger *slog.Logger, accessLog bool) (Handlers, *recorder) {
	t.Helper()

	identity, err := auth.New(
		t.Context(),
		auth.Config{
			Mode:            appkitauth.ModeLocal,
			Logger:          logger,
			SessionLifetime: time.Hour,
			PublicURL:       "http://example.org",
			RoutePrefix:     "/hb",
			SetupToken:      "first-setup-token-at-least-32-characters",
		},
		freshAccounts{},
	)
	require.NoError(t, err)

	pages, err := frontendendpoint.NewPages(testPagesConfig(t, "/hb", logger, ""))
	require.NoError(t, err)

	static, err := fs.Sub(web.Assets, "static")
	require.NoError(t, err)

	repo := &recorder{}
	handlers := New(Config{
		Roles:       role.Set{role.Server, role.Ingestion},
		Logger:      logger,
		AccessLog:   accessLog,
		Pages:       pages,
		RoutePrefix: "/hb",
		PublicURL:   "http://example.org",
		Static:      static,
		Identity:    identity,
		Signals:     repo,
	})
	return handlers, repo
}
