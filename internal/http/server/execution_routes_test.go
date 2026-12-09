package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ReportExecution captures run reports in the existing public-route fixture.
func (s *recorder) ReportExecution(_ context.Context, id, token string, report signal.RunReport) error {
	s.received = id
	s.token = token
	s.run = report
	return s.err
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
		handlers.Application.ServeHTTP(w, r)
		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "backup", repo.received)
		assert.Equal(t, token, repo.token)
		assert.Equal(t, signal.RunReport{Action: signal.RunStart, ID: rid}, repo.run)
		w = httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/ping/backup/9?rid="+rid, nil))
		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, signal.RunFailure, repo.run.Action)
		require.NotNil(t, repo.run.ExitCode)
		assert.Equal(t, 9, *repo.run.ExitCode)
		w = httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/ping/backup?rid="+rid, nil))
		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, signal.RunSuccess, repo.run.Action)
	})
	t.Run("invalid IDs and exit codes never reach persistence", func(t *testing.T) {
		t.Parallel()
		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/ping/backup/start?rid=invalid", nil))
		assert.Equal(t, http.StatusBadRequest, w.Code)
		w = httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/ping/backup/256", nil))
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Empty(t, repo.received)
	})
	t.Run("HEAD does not start a run", func(t *testing.T) {
		t.Parallel()
		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest(http.MethodHead, "/hb/ping/backup/start", nil))
		assert.Equal(t, http.StatusMethodNotAllowed, w.Code)
		assert.Empty(t, repo.received)
	})
}
