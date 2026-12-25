package ingestion

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPingResponseHeaders(t *testing.T) {
	t.Parallel()

	handler := pingHandler(func(*http.Request, string, string) error { return nil }, slog.Default())

	t.Run("standalone handler disables caching", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ping/id", nil))
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, []string{"no-store"}, w.Header().Values("Cache-Control"))
	})

	t.Run("preserves an existing exact no-store value", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		values := []string{"no-store"}
		w.Header()["Cache-Control"] = values
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ping/id", nil))
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Same(t, &values[0], &w.Header().Values("Cache-Control")[0])
	})

	t.Run("replaces conflicting cache directives", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		w.Header()["Cache-Control"] = []string{"no-store", "public"}
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ping/id", nil))
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, []string{"no-store"}, w.Header().Values("Cache-Control"))
	})
}
