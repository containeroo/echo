package load

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBurst(t *testing.T) {
	t.Parallel()

	t.Run("each target goes to one replica", func(t *testing.T) {
		t.Parallel()
		var mu sync.Mutex
		var paths []string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			paths = append(paths, r.URL.Path)
			mu.Unlock()
			_, _ = fmt.Fprintln(w, "OK")
		}))
		defer server.Close()
		urls := [][]string{{server.URL + "/a/1", server.URL + "/a/2", server.URL + "/a/3"}, {server.URL + "/b/1", server.URL + "/b/2", server.URL + "/b/3"}}
		session := NewSession(urls, 4)
		defer session.Close() // nolint:errcheck
		result, err := session.Burst(t.Context(), 30*time.Millisecond)
		require.NoError(t, err)
		mu.Lock()
		defer mu.Unlock()
		assert.ElementsMatch(t, []string{"/a/1", "/b/2", "/a/3"}, paths)
		assert.Equal(t, []int64{2, 1}, result.Replicas)
		assert.GreaterOrEqual(t, result.Burst.LastStart, 20*time.Millisecond)
		assert.Equal(t, int64(3), result.Successful)
	})

	t.Run("late work drains and rejected requests are counted", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/slow" {
				time.Sleep(20 * time.Millisecond)
				_, _ = fmt.Fprintln(w, "OK")
				return
			}
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer server.Close()
		session := NewSession([][]string{{server.URL + "/slow", server.URL + "/rejected"}}, 1)
		defer session.Close() // nolint:errcheck
		result, err := session.Burst(t.Context(), time.Millisecond)
		require.NoError(t, err)
		assert.Equal(t, int64(1), result.Successful)
		assert.Equal(t, int64(1), result.failures["HTTP 503"])
		assert.Less(t, result.Burst.Started, int64(2))
		assert.Zero(t, result.Burst.Acknowledged)
		assert.Positive(t, result.Burst.Drain)
		assert.Positive(t, result.Burst.MaxLag)
	})

	t.Run("cancelled phase cannot publish partial results", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		session := NewSession([][]string{{"unused"}}, 1)
		defer session.Close() // nolint:errcheck
		_, err := session.Burst(ctx, time.Second)
		require.ErrorIs(t, err, context.Canceled)
	})
}
