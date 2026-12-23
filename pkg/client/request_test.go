package client

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/pkg/protocol"
)

func TestPost(t *testing.T) {
	t.Parallel()

	t.Run("does not follow redirects", func(t *testing.T) {
		t.Parallel()

		var redirected atomic.Bool
		destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			redirected.Store(true)
			w.WriteHeader(http.StatusOK)
		}))
		defer destination.Close()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
		}))
		defer server.Close()
		api, err := New(server.URL+"/ping/backup", strings.Repeat("a", 32), WithRequestTimeout(time.Second))
		require.NoError(t, err)

		require.ErrorContains(t, api.post(t.Context(), api.url.String(), "", "text/plain; charset=utf-8"), "HTTP 307")
		assert.False(t, redirected.Load())
	})

	t.Run("does not expose response bodies", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "private database error", http.StatusServiceUnavailable)
		}))
		defer server.Close()
		api, err := New(server.URL+"/ping/backup", "", WithRequestTimeout(time.Second))
		require.NoError(t, err)

		err = api.post(t.Context(), api.url.String(), "", "text/plain; charset=utf-8")
		require.ErrorContains(t, err, "HTTP 503")
		assert.NotContains(t, err.Error(), "private database error")
	})

	t.Run("cancellation is preserved", func(t *testing.T) {
		t.Parallel()

		api, err := New("http://127.0.0.1:1/ping/backup", "", WithRequestTimeout(time.Second))
		require.NoError(t, err)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		require.ErrorIs(t, api.post(ctx, api.url.String(), "", "text/plain; charset=utf-8"), context.Canceled)
	})
}

func TestPostTimeout(t *testing.T) {
	t.Parallel()

	t.Run("bounds a report after the workload context is canceled", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
				w.WriteHeader(http.StatusOK)
			}
		}))
		defer server.Close()
		api, err := New(server.URL+"/ping/backup", "", WithRequestTimeout(50*time.Millisecond), WithMaxRetries(0))
		require.NoError(t, err)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		id := protocol.NewRunID()

		require.ErrorIs(t, api.Complete(context.WithoutCancel(ctx), id, 0, ""), context.DeadlineExceeded)
	})
}

func TestPostUserAgent(t *testing.T) {
	t.Parallel()

	t.Run("default identifies a development build", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "echo-go/dev", r.UserAgent())
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()
		api, err := New(server.URL+"/ping/job", "")
		require.NoError(t, err)
		require.NoError(t, api.post(t.Context(), api.url.String(), "", "text/plain; charset=utf-8"))
	})

	t.Run("uses the supplied build identity", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "echoctl/1.2.3", r.UserAgent())
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()
		api, err := New(server.URL+"/ping/job", "", WithUserAgent("echoctl/1.2.3"))
		require.NoError(t, err)
		require.NoError(t, api.post(t.Context(), api.url.String(), "", "text/plain; charset=utf-8"))
	})
}

func TestPostReusesConnection(t *testing.T) {
	t.Parallel()

	addresses := make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		addresses <- r.RemoteAddr
		_, _ = io.WriteString(w, "OK\n")
	}))
	defer server.Close()
	api, err := New(server.URL+"/ping/job", "")
	require.NoError(t, err)
	// Other parallel httptest servers may close the global transport's idle connections.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	defer transport.CloseIdleConnections()
	api.http.Transport = transport

	require.NoError(t, api.Ping(t.Context()))
	require.NoError(t, api.Ping(t.Context()))
	assert.Equal(t, <-addresses, <-addresses)
}
