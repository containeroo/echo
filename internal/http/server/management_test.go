package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/containeroo/echo/internal/metrics"
	"github.com/stretchr/testify/assert"
)

func TestManagementMetrics(t *testing.T) {
	t.Parallel()

	t.Run("metrics disabled", func(t *testing.T) {
		t.Parallel()

		h := newManagement(Config{})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))

		assert.Equal(t, http.StatusNotFound, w.Code)

		w = httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))

		assert.Equal(t, http.StatusNoContent, w.Code)
	})

	t.Run("metrics enabled without route prefix", func(t *testing.T) {
		t.Parallel()

		h := newManagement(Config{
			RoutePrefix:    "/hb",
			MetricsEnabled: true,
			Metrics:        metrics.NewRegistry(true, "test", nil),
		})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), `echo_build_info{version="test"} 1`)

		w = httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/hb/metrics", nil))

		assert.Equal(t, http.StatusNotFound, w.Code)
	})
}
