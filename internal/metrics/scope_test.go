package metrics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMetricsScopes(t *testing.T) {
	t.Parallel()
	var calls atomic.Int64
	r := NewRegistry(true, "test", func(context.Context) (signal.OperationalSnapshot, error) {
		calls.Add(1)
		return signal.OperationalSnapshot{Signals: 42}, nil
	})
	handler := r.Metrics()
	instance := httptest.NewRecorder()
	handler.ServeHTTP(instance, httptest.NewRequest(http.MethodGet, "/metrics?scope=instance", nil))
	assert.Equal(t, http.StatusOK, instance.Code)
	assert.Contains(t, instance.Body.String(), "echo_build_info")
	assert.NotContains(t, instance.Body.String(), "echo_signals ")
	assert.Zero(t, calls.Load())
	database := httptest.NewRecorder()
	handler.ServeHTTP(database, httptest.NewRequest(http.MethodGet, "/metrics?scope=database", nil))
	assert.Equal(t, http.StatusOK, database.Code)
	assert.Contains(t, database.Body.String(), "echo_signals 42")
	assert.NotContains(t, database.Body.String(), "echo_build_info")
	assert.Equal(t, int64(1), calls.Load())
	assert.Contains(t, scrape(t, r), "echo_signals 42")
	assert.Equal(t, int64(2), calls.Load())
}

func TestInstanceGatherer(t *testing.T) {
	t.Parallel()

	t.Run("disabled metrics have no gatherer", func(t *testing.T) {
		t.Parallel()

		assert.Nil(t, NewRegistry(false, "test", nil).InstanceGatherer())
	})

	t.Run("does not read shared database statistics", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int64
		registry := NewRegistry(true, "test", func(context.Context) (signal.OperationalSnapshot, error) {
			calls.Add(1)
			return signal.OperationalSnapshot{}, nil
		})

		families, err := registry.InstanceGatherer().Gather()
		require.NoError(t, err)

		var names []string
		for _, family := range families {
			names = append(names, family.GetName())
		}

		assert.Contains(t, names, "echo_build_info")
		assert.NotContains(t, names, "echo_signals")
		assert.Zero(t, calls.Load())
	})
}
