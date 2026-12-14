package client

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/pkg/protocol"
)

func TestRetryOptions(t *testing.T) {
	t.Parallel()

	t.Run("defaults", func(t *testing.T) {
		t.Parallel()
		api, err := New("https://echo.example.com/ping/job", "")
		require.NoError(t, err)
		assert.Equal(t, 3, api.options.maxRetries)
		assert.Equal(t, time.Second, api.options.retryInitialDelay)
		assert.Equal(t, 10*time.Second, api.options.retryMaxDelay)
		assert.Equal(t, 15*time.Second, api.options.reportTimeout)
	})

	t.Run("rejects invalid budgets", func(t *testing.T) {
		t.Parallel()
		_, err := New("https://echo.example.com/ping/job", "", WithMaxRetries(-1))
		require.Error(t, err)
		_, err = New("https://echo.example.com/ping/job", "", WithRetryInitialDelay(0))
		require.Error(t, err)
		_, err = New("https://echo.example.com/ping/job", "", WithRetryMaxDelay(time.Millisecond))
		require.Error(t, err)
		_, err = New("https://echo.example.com/ping/job", "", WithReportTimeout(0))
		require.Error(t, err)
	})
}

func TestRetryAfter(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

	t.Run("seconds and dates", func(t *testing.T) {
		t.Parallel()
		delay, ok := parseRetryAfter(" 3 ", now)
		assert.True(t, ok)
		assert.Equal(t, 3*time.Second, delay)
		delay, ok = parseRetryAfter(now.Add(4*time.Second).Format(http.TimeFormat), now)
		assert.True(t, ok)
		assert.Equal(t, 4*time.Second, delay)
		delay, ok = parseRetryAfter(now.Add(-time.Minute).Format(http.TimeFormat), now)
		assert.True(t, ok)
		assert.Zero(t, delay)
		delay, ok = parseRetryAfter("0", now)
		assert.True(t, ok)
		assert.Zero(t, delay)
	})

	t.Run("malformed and oversized headers", func(t *testing.T) {
		t.Parallel()
		for _, value := range []string{"", "-1", "+1", "1.5", "999999999999999999999x", "private"} {
			_, ok := parseRetryAfter(value, now)
			assert.False(t, ok, value)
		}
		delay, ok := parseRetryAfter("999999999999999999999999", now)
		assert.True(t, ok)
		assert.Equal(t, time.Duration(math.MaxInt64), delay)
	})

	t.Run("jitter respects server minimum and local cap", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 4*time.Second, nextBackoff(2*time.Second, 10*time.Second))
		assert.Equal(t, 10*time.Second, nextBackoff(8*time.Second, 10*time.Second))
		assert.Equal(t, time.Duration(math.MaxInt64), nextBackoff(time.Duration(math.MaxInt64), time.Duration(math.MaxInt64)))
		for range 32 {
			delay := retryDelay(time.Second, &HTTPError{StatusCode: 429, RetryAfter: 3 * time.Second, HasRetryAfter: true})
			assert.GreaterOrEqual(t, delay, 3500*time.Millisecond)
			assert.LessOrEqual(t, delay, 4*time.Second)
		}
	})
}

func TestReportRetries(t *testing.T) {
	t.Parallel()

	t.Run("ordinary ping retries explicit overload", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			switch calls.Add(1) {
			case 1:
				w.WriteHeader(http.StatusTooManyRequests)
			case 2:
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusServiceUnavailable)
			default:
				w.WriteHeader(http.StatusOK)
			}
		}))
		defer server.Close()
		api, err := New(server.URL+"/ping/job", "", WithRetryInitialDelay(time.Millisecond))
		require.NoError(t, err)
		require.NoError(t, api.Ping(t.Context()))
		assert.Equal(t, int32(3), calls.Load())
	})

	t.Run("waits for Retry-After before replaying", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if calls.Add(1) == 1 {
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()
		api, err := New(server.URL+"/ping/job", "", WithRetryInitialDelay(time.Millisecond))
		require.NoError(t, err)
		started := time.Now()
		require.NoError(t, api.Ping(t.Context()))
		assert.GreaterOrEqual(t, time.Since(started), time.Second)
		assert.Equal(t, int32(2), calls.Load())
	})

	t.Run("correlated completion replays exactly the same report", func(t *testing.T) {
		t.Parallel()
		id := protocol.NewRunID()
		token := strings.Repeat("a", 32)
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			assert.NoError(t, err)
			assert.Equal(t, "done", string(body))
			assert.Equal(t, "Bearer "+token, r.Header.Get("Authorization"))
			assert.Equal(t, "/echo/ping/job/0", r.URL.Path)
			assert.Equal(t, id, r.URL.Query().Get(protocol.RunIDQuery))
			if calls.Add(1) == 1 {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()
		api, err := New(server.URL+"/echo/ping/job", token, WithRetryInitialDelay(time.Millisecond))
		require.NoError(t, err)
		require.NoError(t, api.Complete(t.Context(), id, 0, "done"))
		assert.Equal(t, int32(2), calls.Load())
	})

	t.Run("ambiguous rejection does not replay ordinary or update reports", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer server.Close()
		api, err := New(server.URL+"/ping/job", "", WithRetryInitialDelay(time.Millisecond))
		require.NoError(t, err)
		id := protocol.NewRunID()
		require.Error(t, api.Ping(t.Context()))
		require.Error(t, api.Fail(t.Context(), "", "failure"))
		require.Error(t, api.Complete(t.Context(), "", 0, ""))
		require.Error(t, api.Heartbeat(t.Context(), id))
		require.Error(t, api.Progress(t.Context(), id, "working"))
		assert.Equal(t, int32(5), calls.Load())
	})

	t.Run("permanent errors are typed and never retried", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			http.Error(w, "private details", http.StatusUnauthorized)
		}))
		defer server.Close()
		api, err := New(server.URL+"/ping/job", "", WithRetryInitialDelay(time.Millisecond))
		require.NoError(t, err)
		err = api.Start(t.Context(), protocol.NewRunID())
		var response *HTTPError
		require.ErrorAs(t, err, &response)
		assert.Equal(t, http.StatusUnauthorized, response.StatusCode)
		assert.False(t, response.Retryable())
		assert.NotContains(t, err.Error(), "private details")
		assert.Equal(t, int32(1), calls.Load())
	})

	t.Run("retry budget and disabling retries", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			w.WriteHeader(http.StatusTooManyRequests)
		}))
		defer server.Close()
		api, err := New(server.URL+"/ping/job", "", WithMaxRetries(2), WithRetryInitialDelay(time.Millisecond))
		require.NoError(t, err)
		require.Error(t, api.Ping(t.Context()))
		assert.Equal(t, int32(3), calls.Load())
		api, err = New(server.URL+"/ping/job", "", WithMaxRetries(0))
		require.NoError(t, err)
		require.Error(t, api.Ping(t.Context()))
		assert.Equal(t, int32(4), calls.Load())
	})

	t.Run("server delay beyond report budget returns typed error without retrying early", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer server.Close()
		api, err := New(server.URL+"/ping/job", "", WithReportTimeout(time.Second))
		require.NoError(t, err)
		var response *HTTPError
		require.ErrorAs(t, api.Ping(t.Context()), &response)
		assert.Equal(t, time.Minute, response.RetryAfter)
		assert.True(t, response.HasRetryAfter)
		assert.True(t, response.Retryable())
		assert.Equal(t, int32(1), calls.Load())
	})
}

// retryTransport adapts a function to an HTTP transport for deterministic failure tests.
type retryTransport func(*http.Request) (*http.Response, error)

// RoundTrip invokes the configured test transport.
func (f retryTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestRetryTransport(t *testing.T) {
	t.Parallel()

	t.Run("only correlated reports replay transient network errors", func(t *testing.T) {
		t.Parallel()
		api, err := New("https://echo.example.com/ping/job", "", WithRetryInitialDelay(time.Millisecond))
		require.NoError(t, err)
		var calls int
		api.http.Transport = retryTransport(func(_ *http.Request) (*http.Response, error) {
			calls++
			return nil, syscall.ECONNRESET
		})
		require.Error(t, api.Ping(t.Context()))
		assert.Equal(t, 1, calls)
		require.Error(t, api.Start(t.Context(), protocol.NewRunID()))
		assert.Equal(t, 5, calls)
	})

	t.Run("attempt timeout can recover within the total budget", func(t *testing.T) {
		t.Parallel()
		api, err := New("https://echo.example.com/ping/job", "", WithRequestTimeout(20*time.Millisecond), WithRetryInitialDelay(time.Millisecond))
		require.NoError(t, err)
		var calls int
		api.http.Transport = retryTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				<-req.Context().Done()
				return nil, req.Context().Err()
			}
			return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
		})
		require.NoError(t, api.Start(t.Context(), protocol.NewRunID()))
		assert.Equal(t, 2, calls)
	})

	t.Run("certificate errors are permanent", func(t *testing.T) {
		t.Parallel()
		api, err := New("https://echo.example.com/ping/job", "", WithRetryInitialDelay(time.Millisecond))
		require.NoError(t, err)
		var calls int
		api.http.Transport = retryTransport(func(_ *http.Request) (*http.Response, error) {
			calls++
			return nil, x509.UnknownAuthorityError{}
		})
		require.Error(t, api.Start(t.Context(), protocol.NewRunID()))
		assert.Equal(t, 1, calls)
	})

	t.Run("parent cancellation interrupts retry delay", func(t *testing.T) {
		t.Parallel()
		api, err := New("https://echo.example.com/ping/job", "")
		require.NoError(t, err)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var calls atomic.Int32
		attempted := make(chan struct{})
		api.http.Transport = retryTransport(func(_ *http.Request) (*http.Response, error) {
			if calls.Add(1) == 1 {
				close(attempted)
			}
			return &http.Response{StatusCode: 429, Body: http.NoBody, Header: http.Header{"Retry-After": []string{"5"}}}, nil
		})
		result := make(chan error, 1)
		go func() { result <- api.Ping(ctx) }()
		<-attempted
		cancel()
		select {
		case err := <-result:
			require.ErrorIs(t, err, context.Canceled)
		case <-time.After(time.Second):
			t.Fatal("report did not stop after cancellation")
		}
		assert.Equal(t, int32(1), calls.Load())
	})

	t.Run("total deadline bounds in-flight attempts", func(t *testing.T) {
		t.Parallel()
		api, err := New("https://echo.example.com/ping/job", "", WithReportTimeout(100*time.Millisecond), WithRequestTimeout(time.Second))
		require.NoError(t, err)
		api.http.Transport = retryTransport(func(req *http.Request) (*http.Response, error) {
			<-req.Context().Done()
			return nil, req.Context().Err()
		})
		err = api.Start(t.Context(), protocol.NewRunID())
		assert.True(t, errors.Is(err, context.DeadlineExceeded))
	})
}
