package system

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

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
