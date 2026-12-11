package metrics

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
)

func TestCountsCollector(t *testing.T) {
	t.Parallel()

	t.Run("collects a fresh consistent snapshot per scrape", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int64
		r := NewRegistry(true, "test", func(ctx context.Context) (signal.OperationalSnapshot, error) {
			_, bounded := ctx.Deadline()
			if !bounded {
				return signal.OperationalSnapshot{}, errors.New("missing deadline")
			}
			return signal.OperationalSnapshot{
				Signals:             10,
				Alerting:            calls.Add(1),
				Pending:             4,
				Inflight:            2,
				ExpiredLeases:       1,
				QueueAgeSeconds:     125.5,
				SchedulerLagSeconds: 3.25,
				Delivered:           7,
				Exhausted:           5,
				Cancelled:           6,
			}, nil
		})
		output := scrape(t, r)
		assert.Contains(t, output, "echo_signals 10")
		assert.Contains(t, output, "echo_alerting 1")
		assert.Contains(t, output, "echo_pending_deliveries 4")
		assert.Contains(t, output, "echo_inflight_deliveries 2")
		assert.Contains(t, output, "echo_expired_delivery_leases 1")
		assert.Contains(t, output, "echo_delivery_queue_age_seconds 125.5")
		assert.Contains(t, output, "echo_scheduler_lag_seconds 3.25")
		assert.Contains(t, output, `echo_retained_delivery_outcomes{status="delivered"} 7`)
		assert.Contains(t, output, `echo_retained_delivery_outcomes{status="exhausted"} 5`)
		assert.Contains(t, output, `echo_retained_delivery_outcomes{status="cancelled"} 6`)
		assert.Contains(t, scrape(t, r), "echo_alerting 2")
		assert.Equal(t, int64(2), calls.Load())
	})

	t.Run("failed counts fail scrape without exposing private errors", func(t *testing.T) {
		t.Parallel()

		r := NewRegistry(true, "test", func(context.Context) (signal.OperationalSnapshot, error) {
			return signal.OperationalSnapshot{}, errors.New("private-database-password")
		})
		w := httptest.NewRecorder()
		r.Metrics().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))

		assert.Equal(t, http.StatusInternalServerError, w.Code)
		assert.NotContains(t, w.Body.String(), "private-database-password")
	})
}
