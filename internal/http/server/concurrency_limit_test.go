package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConcurrencyLimiter(t *testing.T) {
	t.Parallel()

	t.Run("disabled", func(t *testing.T) {
		t.Parallel()
		handler := http.NewServeMux()
		assert.Same(t, handler, newConcurrencyLimiter(0).wrap(handler))
	})

	t.Run("shared capacity", func(t *testing.T) {
		t.Parallel()
		limit := newConcurrencyLimiter(1)
		entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
		first := limit.wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			close(entered)
			<-release
		}))
		second := limit.wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}))
		go func() {
			defer close(done)
			first.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/ping/x", nil))
		}()
		<-entered
		w := httptest.NewRecorder()
		second.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/ping/y/report", nil))
		assert.Equal(t, http.StatusServiceUnavailable, w.Code)
		assert.Equal(t, "1", w.Header().Get("Retry-After"))
		close(release)
		<-done

		w = httptest.NewRecorder()
		second.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/ping/y/report", nil))
		require.Equal(t, http.StatusNoContent, w.Code)
	})
}
