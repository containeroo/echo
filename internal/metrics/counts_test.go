package metrics

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCountsCollector(t *testing.T) {
	t.Parallel()

	t.Run("collects a fresh consistent snapshot per scrape", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int64
		r := NewRegistry(true, "test", func(ctx context.Context) (int64, int64, int64, error) {
			_, bounded := ctx.Deadline()
			if !bounded {
				return 0, 0, 0, errors.New("missing deadline")
			}
			return 10, calls.Add(1), 4, nil
		})
		output := scrape(t, r)
		assert.Contains(t, output, "echo_signals 10")
		assert.Contains(t, output, "echo_alerting 1")
		assert.Contains(t, output, "echo_pending_deliveries 4")
		assert.Contains(t, scrape(t, r), "echo_alerting 2")
		assert.Equal(t, int64(2), calls.Load())
	})

	t.Run("failed counts fail scrape without exposing private errors", func(t *testing.T) {
		t.Parallel()

		r := NewRegistry(true, "test", func(context.Context) (int64, int64, int64, error) {
			return 0, 0, 0, errors.New("private-database-password")
		})
		w := httptest.NewRecorder()
		r.Metrics().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))

		assert.Equal(t, http.StatusInternalServerError, w.Code)
		assert.NotContains(t, w.Body.String(), "private-database-password")
	})
}
