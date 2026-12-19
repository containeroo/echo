package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRequestLimiterRate(t *testing.T) {
	l := newRequestLimiter(2, 0)
	now := time.Now()
	assert.True(t, l.admitRate(now))
	assert.True(t, l.admitRate(now))
	assert.False(t, l.admitRate(now))
	assert.True(t, l.admitRate(now.Add(500*time.Millisecond)))
}

func TestRequestLimiterOutOfOrderTimestamps(t *testing.T) {
	l := newRequestLimiter(2, 0)
	now := l.last
	require.True(t, l.admitRate(now))
	require.True(t, l.admitRate(now))
	require.True(t, l.admitRate(now.Add(time.Second)))
	require.True(t, l.admitRate(now.Add(500*time.Millisecond)))
	assert.False(t, l.admitRate(now.Add(time.Second)))
}

func TestRequestLimiterRateResponse(t *testing.T) {
	l := newRequestLimiter(1, 0)
	h := l.wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	request := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/ping/x", nil))
		return w
	}
	require.Equal(t, http.StatusNoContent, request().Code)
	w := request()
	assert.Equal(t, http.StatusTooManyRequests, w.Code)
	assert.Equal(t, "1", w.Header().Get("Retry-After"))
}

func TestRequestLimiterConcurrency(t *testing.T) {
	l := newRequestLimiter(0, 1)
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	h := l.wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		close(entered)
		<-release
	}))
	go func() {
		defer close(done)
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/ping/x", nil))
	}()
	<-entered
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/ping/y", nil))
	require.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.Equal(t, "1", w.Header().Get("Retry-After"))
	close(release)
	<-done
}

func TestRequestLimiterDisabled(t *testing.T) {
	t.Parallel()
	handler := http.NewServeMux()
	assert.Same(t, handler, newRequestLimiter(0, 0).wrap(handler))
}
