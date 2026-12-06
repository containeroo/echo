package endpoint

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAPIDocs(t *testing.T) {
	t.Parallel()

	t.Run("reference loads only local assets with the prefix", func(t *testing.T) {
		t.Parallel()

		pages, err := NewPages(testPagesConfig(t, "/hb", slog.Default(), ""))
		require.NoError(t, err)

		w := httptest.NewRecorder()
		APIDocs(pages).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/docs", nil))

		require.Equal(t, http.StatusOK, w.Code)

		root := parseRenderedHTML(t, w.Body.String())
		requireElement(
			t,
			root,
			"main",
			map[string]string{
				"id":            "api-reference",
				"data-spec-url": "/hb/api/openapi.yaml",
				"data-api-base": "/hb/api/v1",
			},
		)
		requireElement(
			t,
			root,
			"script",
			map[string]string{"src": "/hb/static/js/scalar.js"},
		)
		requireElement(
			t,
			root,
			"script",
			map[string]string{"src": "/hb/static/js/api-reference.js"},
		)
		value := w.Header().Get("Content-Security-Policy")
		assert.Contains(t, value, "connect-src 'self'")

		value2 := w.Header().Get("Content-Security-Policy")
		assert.Contains(t, value2, "script-src 'self';")
		assert.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
	})
}

func TestOpenAPI(t *testing.T) {
	t.Parallel()

	t.Run("configured public URL and prefix", func(t *testing.T) {
		t.Parallel()

		pages, err := NewPages(testPagesConfig(t, "/hb", slog.Default(), "https://echo.example.org"))
		require.NoError(t, err)
		w := httptest.NewRecorder()
		OpenAPI(pages).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/openapi.yaml", nil))

		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "application/yaml; charset=utf-8", w.Header().Get("Content-Type"))
		assert.Contains(t, w.Body.String(), "https://echo.example.org/hb/api/v1")
		assert.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
	})
}
