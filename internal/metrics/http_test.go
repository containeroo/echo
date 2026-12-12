package metrics

import (
	"net/http"
	"net/http/httptest"
	"testing"

	httpkitresponse "github.com/containeroo/httpkit/response"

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

	t.Run("reuses existing diagnostics writer", func(t *testing.T) {
		t.Parallel()
		r := NewRegistry(true, "test", nil)
		request := httptest.NewRequest(http.MethodGet, "/ping/example", nil)
		w := httptest.NewRecorder()
		tracked := httpkitresponse.NewRequestWriter(w, request)
		handler := r.InstrumentHTTP(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
			require.Same(t, tracked, writer)
			tracked.ErrorReference = "reference"
			writer.WriteHeader(http.StatusInternalServerError)
		}))
		handler.ServeHTTP(tracked, request)
		assert.Equal(t, http.StatusInternalServerError, tracked.Status)
		assert.Equal(t, "reference", tracked.ErrorReference)
		assert.Contains(t, scrape(t, r), `echo_http_requests_total{code="500",method="GET",route="unmatched"} 1`)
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

func TestPingSuccessMetrics(t *testing.T) {
	t.Parallel()

	r := NewRegistry(true, "test", nil)
	mux := http.NewServeMux()
	mux.HandleFunc(ordinaryPingPattern, func(w http.ResponseWriter, request *http.Request) {
		if request.PathValue("id") == "missing" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/ping/{id}/fail", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := r.InstrumentHTTP(mux)
	initial := scrape(t, r)
	assert.Contains(t, initial, `echo_http_requests_total{code="200",method="GET",route="/ping/{id}"} 0`)
	assert.Contains(t, initial, `echo_http_requests_total{code="200",method="POST",route="/ping/{id}"} 0`)

	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/ping/private-id", nil))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/ping/private-id", nil))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/ping/private-id", nil))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/ping/missing", nil))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/ping/private-id/fail", nil))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("CUSTOM", "/ping/private-id", nil))

	output := scrape(t, r)
	assert.Contains(t, output, `echo_http_requests_total{code="200",method="GET",route="/ping/{id}"} 1`)
	assert.Contains(t, output, `echo_http_requests_total{code="200",method="POST",route="/ping/{id}"} 2`)
	assert.Contains(t, output, `echo_http_requests_total{code="404",method="GET",route="/ping/{id}"} 1`)
	assert.Contains(t, output, `echo_http_requests_total{code="200",method="GET",route="/ping/{id}/fail"} 1`)
	assert.Contains(t, output, `echo_http_requests_total{code="200",method="OTHER",route="/ping/{id}"} 1`)
	assert.Contains(t, output, `echo_http_request_duration_seconds_count{method="GET",route="/ping/{id}"} 2`)
	assert.Contains(t, output, `echo_http_request_duration_seconds_count{method="POST",route="/ping/{id}"} 2`)
	assert.NotContains(t, output, "private-id")
}

func BenchmarkPingHTTPMetricHandles(b *testing.B) {
	r := NewRegistry(true, "test", nil)
	handles := r.bindPingSuccessMetrics()
	b.Run("vector_lookup", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			r.httpRequests.WithLabelValues(http.MethodGet, ordinaryPingPattern, "200").Inc()
			r.httpDuration.WithLabelValues(http.MethodGet, ordinaryPingPattern).Observe(0.001)
		}
	})
	b.Run("prebound", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			handles[http.MethodGet].observe(0.001)
		}
	})
}
