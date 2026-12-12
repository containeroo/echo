package metrics

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInstrumentHTTP(t *testing.T) {
	t.Parallel()

	t.Run("uses route patterns and records final status", func(t *testing.T) {
		t.Parallel()

		r := NewRegistry(true, "test", nil)
		mux := http.NewServeMux()
		mux.HandleFunc("GET /groups/{group}/signals/{id}", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})
		handler := r.InstrumentHTTP(mux)
		w := httptest.NewRecorder()
		handler.ServeHTTP(
			w,
			httptest.NewRequest(
				http.MethodGet,
				"/groups/private-group/signals/private-id?secret=private-token",
				nil,
			),
		)

		require.Equal(t, http.StatusNoContent, w.Code)

		output := scrape(t, r)
		assert.Contains(
			t,
			output,
			`echo_http_requests_total{code="204",method="GET",route="/groups/{group}/signals/{id}"} 1`,
		)
		assert.Contains(
			t,
			output,
			`echo_http_request_duration_seconds_count{method="GET",route="/groups/{group}/signals/{id}"} 1`,
		)
		assert.NotContains(t, output, "private-")
	})

	t.Run("records switching protocols as final", func(t *testing.T) {
		t.Parallel()
		r := NewRegistry(true, "test", nil)
		handler := r.InstrumentHTTP(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusSwitchingProtocols)
		}))
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
		assert.Contains(t, scrape(t, r), `echo_http_requests_total{code="101",method="GET",route="unmatched"} 1`)
	})

	t.Run("unmatched requests and arbitrary methods have bounded labels", func(t *testing.T) {
		t.Parallel()

		r := NewRegistry(true, "test", nil)
		handler := r.InstrumentHTTP(http.NotFoundHandler())
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("CUSTOM-A", "/private-id", nil))
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("CUSTOM-B", "/another-id", nil))
		output := scrape(t, r)
		assert.Contains(t, output, `echo_http_requests_total{code="404",method="OTHER",route="unmatched"} 2`)
		assert.NotContains(t, output, "CUSTOM-")
		assert.NotContains(t, output, "private-id")
	})

	t.Run("automatic redirects never disclose concrete paths", func(t *testing.T) {
		t.Parallel()

		r := NewRegistry(true, "test", nil)
		mux := http.NewServeMux()
		mux.Handle("GET /groups/{group}/", http.NotFoundHandler())
		handler := r.InstrumentHTTP(mux)

		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/groups/private-id", nil))
		require.Equal(t, http.StatusTemporaryRedirect, w.Code)

		w = httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/groups//other-private-id", nil))
		require.Equal(t, http.StatusTemporaryRedirect, w.Code)

		output := scrape(t, r)
		assert.Contains(t, output, `echo_http_requests_total{code="307",method="GET",route="unmatched"} 2`)
		assert.NotContains(t, output, "private-id")
	})

	t.Run("disabled instrumentation forwards requests unchanged", func(t *testing.T) {
		t.Parallel()

		r := NewRegistry(false, "test", nil)
		handler := r.InstrumentHTTP(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))

		assert.Equal(t, http.StatusNoContent, w.Code)
	})
}

func TestRequestLabels(t *testing.T) {
	t.Parallel()

	t.Run("unmatched route", func(t *testing.T) {
		t.Parallel()

		_, route := requestLabels(http.MethodGet, "")
		assert.Equal(t, "unmatched", route)
	})

	t.Run("ping fallback with slash", func(t *testing.T) {
		t.Parallel()

		_, route := requestLabels(http.MethodGet, "/ping/")
		assert.Equal(t, "unmatched", route)
	})

	t.Run("ping fallback without slash", func(t *testing.T) {
		t.Parallel()

		_, route := requestLabels(http.MethodGet, "/ping")
		assert.Equal(t, "unmatched", route)
	})

	t.Run("registered ping route", func(t *testing.T) {
		t.Parallel()

		method, route := requestLabels(http.MethodPost, "POST /ping/{slug}")
		assert.Equal(t, http.MethodPost, method)
		assert.Equal(t, "/ping/{slug}", route)
	})
}
