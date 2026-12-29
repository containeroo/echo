package server

import (
	"bytes"
	"encoding/json"
	"image/png"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/internal/http/auth"
	frontendendpoint "github.com/containeroo/echo/internal/http/endpoint/frontend"
	"github.com/containeroo/echo/internal/metrics"
	"github.com/containeroo/echo/internal/role"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/protocol"
	"github.com/containeroo/echo/web"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAccessLog(t *testing.T) {
	t.Parallel()

	t.Run("records completed request without credentials", func(t *testing.T) {
		t.Parallel()

		var output bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&output, nil))
		handlers, repo := routeFixtureWithLogging(t, logger, true)
		repo.err = signal.ErrUnauthorized
		output.Reset()

		r := httptest.NewRequest(http.MethodPost, "/hb/ping/watchdog?token=query-secret", nil)
		r.Header.Set("Authorization", "Bearer header-secret")
		r.Header.Set("Cookie", "session=cookie-secret")
		w := httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, r)

		require.Equal(t, http.StatusUnauthorized, w.Code)

		var entry map[string]any
		require.NoError(t, json.Unmarshal(output.Bytes(), &entry))
		assert.Equal(t, "request_complete", entry["event"])
		assert.Equal(t, http.MethodPost, entry["method"])
		assert.Equal(t, "/ping/watchdog", entry["path"])
		assert.Equal(t, float64(http.StatusUnauthorized), entry["status"])
		assert.Contains(t, entry, "duration")
		assert.NotContains(t, output.String(), "query-secret")
		assert.NotContains(t, output.String(), "header-secret")
		assert.NotContains(t, output.String(), "cookie-secret")
	})

	t.Run("disabled access logging", func(t *testing.T) {
		t.Parallel()

		var output bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&output, nil))
		handlers, _ := routeFixtureWithLogging(t, logger, false)
		output.Reset()

		w := httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/ping/watchdog", nil))

		require.Equal(t, http.StatusOK, w.Code)
		assert.NotContains(t, output.String(), "request_complete")
	})

	t.Run("management requests are not logged", func(t *testing.T) {
		t.Parallel()

		var output bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&output, nil))
		handlers, _ := routeFixtureWithLogging(t, logger, true)
		output.Reset()

		w := httptest.NewRecorder()
		handlers.Management.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))

		require.Equal(t, http.StatusNoContent, w.Code)
		assert.NotContains(t, output.String(), "request_complete")
	})
}

func TestAPIDocumentationRoutes(t *testing.T) {
	t.Parallel()

	t.Run("documentation page requires browser authentication", func(t *testing.T) {
		t.Parallel()

		handlers, _ := documentationRoutes(t)
		w := httptest.NewRecorder()
		handlers.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/hb/api/docs", nil))

		require.Equal(t, http.StatusSeeOther, w.Code)
		assert.Equal(t, "/hb/setup", w.Header().Get("Location"))
		assert.NotContains(t, w.Body.String(), "data-spec-url")
	})

	t.Run("specification requires authentication", func(t *testing.T) {
		t.Parallel()

		handlers, _ := documentationRoutes(t)
		w := httptest.NewRecorder()
		handlers.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/hb/api/openapi.yaml", nil))

		assert.Equal(t, http.StatusUnauthorized, w.Code)
		assert.Contains(t, w.Header().Get("WWW-Authenticate"), "Bearer")
	})

	t.Run("read only bearer token can download prefixed specification", func(t *testing.T) {
		t.Parallel()

		handlers, token := documentationRoutes(t)
		r := httptest.NewRequest(http.MethodGet, "/hb/api/openapi.yaml", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		handlers.ServeHTTP(w, r)

		require.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), "https://example.org/hb/api/v1")
		assert.Equal(t, "application/yaml; charset=utf-8", w.Header().Get("Content-Type"))
		assert.NotContains(t, w.Header().Get("Content-Security-Policy"), "unsafe-inline")
	})
}

// documentationRoutes constructs the real application router with a read-only token fixture.
func documentationRoutes(t *testing.T) (http.Handler, string) {
	t.Helper()

	logger := slog.Default()
	identity, err := auth.New(
		t.Context(),
		auth.Config{
			Mode:            appkitauth.ModeLocal,
			Logger:          logger,
			SessionLifetime: time.Hour,
			PublicURL:       "https://example.org",
			RoutePrefix:     "/hb",
			SetupToken:      "first-setup-token-at-least-32-characters",
		},
		freshAccounts{},
	)
	require.NoError(t, err)

	pages, err := frontendendpoint.NewPages(testPagesConfig(t, "/hb", logger, "https://example.org"))
	require.NoError(t, err)

	token, _, err := apitoken.Generate()
	require.NoError(t, err)

	handlers := New(Config{
		Roles:       role.Set{role.Server, role.Ingestion},
		Logger:      logger,
		Pages:       pages,
		RoutePrefix: "/hb",
		PublicURL:   "https://example.org",
		Static:      web.Assets,
		Identity:    identity,
		Signals:     &recorder{},
		Tokens: apiTokenFixture{
			digest: security.Digest(token),
			principal: apitoken.Principal{
				TokenID:  "fixture",
				Kind:     apitoken.Group,
				GroupID:  "hq",
				ReadOnly: true,
			},
		},
	})
	return handlers.Application, token
}

func TestApplicationMetrics(t *testing.T) {
	t.Parallel()

	t.Run("records prefixed application routes but excludes management scrapes", func(t *testing.T) {
		t.Parallel()

		logger := slog.Default()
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

		token, _, err := apitoken.Generate()
		require.NoError(t, err)

		registry := metrics.NewRegistry(true, "test", nil)
		handlers := New(Config{
			Roles:          role.Set{role.Server, role.Ingestion},
			Logger:         logger,
			AccessLog:      true,
			MetricsEnabled: true,
			Metrics:        registry,
			Pages:          pages,
			RoutePrefix:    "/hb",
			PublicURL:      "http://example.org",
			Static:         web.Assets,
			Identity:       identity,
			Signals:        apiSignalFixture{},
			Groups:         apiGroupFixture{},
			Tokens: apiTokenFixture{
				digest: security.Digest(token),
				principal: apitoken.Principal{
					TokenID: "fixture",
					Kind:    apitoken.Group,
					GroupID: apiGroupID,
				},
			},
		})
		w := httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(
			w,
			httptest.NewRequest(http.MethodPost, "/hb/ping/private-signal", nil),
		)

		require.Equal(t, http.StatusOK, w.Code)

		w = httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/hb/setup", nil))

		require.Equal(t, http.StatusOK, w.Code)

		w = httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/hb/groups/private-group/signals", nil))
		require.Equal(t, http.StatusSeeOther, w.Code)

		w = httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/hb/api/v1/groups/private-group/signals/private-id", nil))
		require.Equal(t, http.StatusUnauthorized, w.Code)

		w = httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/hb/api/v1/private-unknown", nil))
		require.Equal(t, http.StatusNotFound, w.Code)
		assert.Equal(t, "text/plain; charset=utf-8", w.Header().Get("Content-Type"))

		w = httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest(http.MethodPatch, "/hb/api/v1/groups/private-group/signals/private-id", nil))
		require.Equal(t, http.StatusMethodNotAllowed, w.Code)
		assert.Equal(t, "DELETE, GET, HEAD, PUT", w.Header().Get("Allow"))
		assert.Equal(t, "text/plain; charset=utf-8", w.Header().Get("Content-Type"))

		w = httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/groups/private-group/signals", nil))
		require.Equal(t, http.StatusForbidden, w.Code)

		w = httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/api/docs", nil))
		require.Equal(t, http.StatusMethodNotAllowed, w.Code)
		assert.Equal(t, "GET, HEAD", w.Header().Get("Allow"))

		// Bearer-authenticated writes must bypass browser origin protection.
		r := httptest.NewRequest(
			http.MethodPost,
			"/hb/api/v1/groups/hq/signals",
			strings.NewReader(`{"title":"Backup","every":"24h"}`),
		)
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		w = httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, r)

		require.Equal(t, http.StatusCreated, w.Code)
		assert.Contains(t, w.Body.String(), `"id":"created"`)

		handlers.Management.ServeHTTP(
			httptest.NewRecorder(),
			httptest.NewRequest(
				http.MethodGet,
				"/healthz",
				nil,
			),
		)
		w = httptest.NewRecorder()
		handlers.Management.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))

		require.Equal(t, http.StatusOK, w.Code)

		output := w.Body.String()
		assert.Contains(t, output, `echo_http_requests_total{code="200",method="POST",route="/ping/{id}"} 1`)
		assert.Contains(t, output, `echo_http_requests_total{code="200",method="GET",route="/setup"} 1`)
		assert.Contains(t, output, `echo_http_requests_total{code="303",method="GET",route="/groups/{group}/signals"} 1`)
		assert.Contains(t, output, `echo_http_requests_total{code="401",method="GET",route="/api/v1/groups/{group}/signals/{id}"} 1`)
		assert.Contains(t, output, `echo_http_requests_total{code="404",method="GET",route="unmatched"} 1`)
		assert.Contains(t, output, `echo_http_requests_total{code="405",method="PATCH",route="unmatched"} 1`)
		assert.Contains(t, output, `echo_http_requests_total{code="201",method="POST",route="/api/v1/groups/{group}/signals"} 1`)
		assert.NotContains(t, output, "private-")
		assert.NotContains(t, output, token)
		assert.NotContains(t, output, `route="/healthz"`)
		assert.NotContains(t, output, `route="/metrics"`)
	})
}

func TestFailureMessageRoutes(t *testing.T) {
	t.Parallel()

	t.Run("failure with a body reaches the execution reporter", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/ping/backup/fail", strings.NewReader("Disk full")))
		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "backup", repo.received)
		assert.Equal(t, protocol.RunFailure, repo.run.Action)
		assert.Equal(t, "Disk full", repo.run.FailureMessage)
	})

	t.Run("empty body reaches the same execution reporter", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/ping/backup/fail", nil))
		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "backup", repo.received)
		assert.Equal(t, protocol.RunFailure, repo.run.Action)
		assert.Empty(t, repo.run.FailureMessage)
	})

	t.Run("invalid and oversized body never reach persistence", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/ping/backup/7", strings.NewReader(strings.Repeat("x", protocol.MaxMessageBytes+1))))
		assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
		w = httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/ping/backup/fail", strings.NewReader("\x00")))
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Empty(t, repo.received)
		assert.Empty(t, repo.failed)
	})
}

func TestExecutionRoutes(t *testing.T) {
	t.Parallel()

	t.Run("start and correlated completion use the same bearer authentication", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		const rid = "00000000-0000-4000-8000-000000000001"
		r := httptest.NewRequest(http.MethodPost, "/hb/ping/backup/start?rid="+rid, nil)
		const token = "0123456789abcdef0123456789abcdef"
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, r)
		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "backup", repo.received)
		assert.Equal(t, token, repo.token)
		assert.Equal(t, protocol.RunReport{Action: protocol.RunStart, ID: rid}, repo.run)
		w = httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/ping/backup/9?rid="+rid, nil))
		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, protocol.RunFailure, repo.run.Action)
		require.NotNil(t, repo.run.ExitCode)
		assert.Equal(t, 9, *repo.run.ExitCode)
		w = httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/ping/backup?rid="+rid, nil))
		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, protocol.RunSuccess, repo.run.Action)
	})

	t.Run("invalid IDs and exit codes never reach persistence", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/ping/backup/start?rid=invalid", nil))
		assert.Equal(t, http.StatusBadRequest, w.Code)
		w = httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/ping/backup/256", nil))
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Empty(t, repo.received)
	})

	t.Run("HEAD does not start a run", func(t *testing.T) {
		t.Parallel()

		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, httptest.NewRequest(http.MethodHead, "/hb/ping/backup/start", nil))
		assert.Equal(t, http.StatusMethodNotAllowed, w.Code)
		assert.Empty(t, repo.received)
	})
}

func TestExecutionUpdateRoutes(t *testing.T) {
	t.Parallel()

	const rid = "00000000-0000-4000-8000-000000000001"
	t.Run("progress uses the existing authenticated reporting route", func(t *testing.T) {
		t.Parallel()
		handlers, repo := routeFixture(t)
		r := httptest.NewRequest(http.MethodPost, "/hb/ping/backup/progress?rid="+rid, strings.NewReader("Uploading"))
		const token = "0123456789abcdef0123456789abcdef"
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, r)
		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "backup", repo.received)
		assert.Equal(t, token, repo.token)
		assert.Equal(t, protocol.RunReport{ID: rid, Action: protocol.RunProgress, ProgressMessage: "Uploading"}, repo.run)
	})

	t.Run("heartbeat without correlation is rejected before persistence", func(t *testing.T) {
		t.Parallel()
		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Ingestion.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/ping/backup/heartbeat", nil))
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Empty(t, repo.received)
	})
}

func TestAppleTouchIcon(t *testing.T) {
	t.Parallel()

	handlers, _ := routeFixture(t)
	request := httptest.NewRequest(http.MethodGet, "/hb/static/assets/apple-touch-icon.png", nil)
	response := httptest.NewRecorder()
	handlers.Application.ServeHTTP(response, request)

	require.Equal(t, http.StatusOK, response.Code)
	assert.Equal(t, "image/png", response.Header().Get("Content-Type"))
	icon, err := png.DecodeConfig(response.Body)
	require.NoError(t, err)
	assert.Equal(t, 180, icon.Width)
	assert.Equal(t, 180, icon.Height)
}
