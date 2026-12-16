package system

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRefresh(t *testing.T) {
	t.Parallel()
	var scrapes, queries atomic.Int64
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scrapes.Add(1)
		assert.Equal(t, "instance", r.URL.Query().Get("scope"))
		fmt.Fprintln(w, "# TYPE echo_build_info gauge\necho_build_info{version=\"test\"} 1") // nolint:errcheck
	}))
	defer remote.Close()
	address := strings.TrimPrefix(remote.URL, "http://")
	service, err := New([]string{address, address}, nil, func(context.Context) (signal.OperationalSnapshot, error) {
		queries.Add(1)
		return signal.OperationalSnapshot{Signals: 42}, nil
	})
	require.NoError(t, err)
	assert.True(t, service.Latest().At.IsZero())
	assert.Zero(t, scrapes.Load())
	snapshot := service.Refresh(t.Context())
	require.Len(t, snapshot.Instances, 1)
	assert.Empty(t, snapshot.Instances[0].Error)
	assert.Equal(t, "test", snapshot.Instances[0].Version)
	require.NotNil(t, snapshot.Database)
	assert.EqualValues(t, 42, snapshot.Database.Signals)
	assert.Equal(t, snapshot, service.Refresh(t.Context()))
	assert.EqualValues(t, 1, scrapes.Load())
	assert.EqualValues(t, 1, queries.Load())
}

func TestInvalidTarget(t *testing.T) {
	t.Parallel()
	_, err := New([]string{"http://example.com/path"}, nil, nil)
	require.Error(t, err)
}

func TestCanceledRefresh(t *testing.T) {
	t.Parallel()

	t.Run("already canceled request does not start collection", func(t *testing.T) {
		t.Parallel()

		var queries atomic.Int64
		service, err := New(nil, nil, func(context.Context) (signal.OperationalSnapshot, error) {
			queries.Add(1)
			return signal.OperationalSnapshot{}, nil
		})
		require.NoError(t, err)

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		assert.True(t, service.Refresh(ctx).At.IsZero())
		assert.True(t, service.Latest().At.IsZero())
		assert.Zero(t, queries.Load())
	})

	t.Run("canceled collection preserves the previous snapshot and permits retry", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		var queries atomic.Int64
		service, err := New(nil, nil, func(ctx context.Context) (signal.OperationalSnapshot, error) {
			if queries.Add(1) == 2 {
				cancel()
				return signal.OperationalSnapshot{}, ctx.Err()
			}
			return signal.OperationalSnapshot{Signals: 42}, nil
		})
		require.NoError(t, err)

		first := service.Refresh(t.Context())
		require.NotNil(t, first.Database)
		// Expire the cache without waiting for the refresh interval.
		service.latest.At = time.Now().Add(-refreshInterval)
		previous := service.Latest()

		assert.Equal(t, previous, service.Refresh(ctx))
		assert.Equal(t, previous, service.Latest())

		retried := service.Refresh(t.Context())
		require.NotNil(t, retried.Database)
		assert.EqualValues(t, 42, retried.Database.Signals)
		assert.True(t, retried.At.After(previous.At))
		assert.EqualValues(t, 3, queries.Load())
	})
}
