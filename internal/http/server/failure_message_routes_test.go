package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFailureMessageRoutes(t *testing.T) {
	t.Parallel()
	t.Run("legacy failure with a body reaches the execution reporter", func(t *testing.T) {
		t.Parallel()
		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/ping/backup/fail", strings.NewReader("Disk full")))
		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "backup", repo.received)
		assert.Equal(t, signal.RunFailure, repo.run.Action)
		assert.Equal(t, "Disk full", repo.run.FailureMessage)
	})
	t.Run("empty body retains legacy failure route", func(t *testing.T) {
		t.Parallel()
		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/ping/backup/fail", nil))
		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "backup", repo.failed)
	})
	t.Run("invalid and oversized body never reach persistence", func(t *testing.T) {
		t.Parallel()
		handlers, repo := routeFixture(t)
		w := httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/ping/backup/7", strings.NewReader(strings.Repeat("x", signal.MaxFailureMessageBytes+1))))
		assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
		w = httptest.NewRecorder()
		handlers.Application.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/hb/ping/backup/fail", strings.NewReader("\x00")))
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Empty(t, repo.received)
		assert.Empty(t, repo.failed)
	})
}
