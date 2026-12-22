package metrics

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/maintenance"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMaintenanceObserver(t *testing.T) {
	t.Parallel()
	t.Run("disabled", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, NewRegistry(false, "test", nil).MaintenanceObserver())
	})
	t.Run("committed rows and deferred batches", func(t *testing.T) {
		t.Parallel()
		r := NewRegistry(true, "test", nil)
		observer := r.MaintenanceObserver()
		require.NotNil(t, observer)
		assert.Contains(t, scrape(t, r), `echo_maintenance_deleted_rows_total{category="pings"} 0`)
		observer.ObserveBatch(maintenance.Pings, maintenance.Success, 4000, time.Millisecond)
		observer.ObserveBatch(maintenance.Pings, maintenance.Deferred, 100, time.Millisecond)
		observer.ObserveCycle(maintenance.Deferred, time.Second)
		observer.ObserveBacklog(3, true)
		output := scrape(t, r)
		assert.Contains(t, output, `echo_maintenance_pending_sweeps{schedule="general"} 3`)
		assert.Contains(t, output, `echo_maintenance_pending_sweeps{schedule="pings"} 1`)
		observer.ObserveBacklog(0, false)
		assert.Contains(t, scrape(t, r), `echo_maintenance_pending_sweeps{schedule="pings"} 0`)
		assert.Contains(t, output, `echo_maintenance_deleted_rows_total{category="pings"} 4000`)
		assert.Contains(t, output, `echo_maintenance_batches_total{category="pings",outcome="deferred"} 1`)
		assert.Contains(t, output, `echo_maintenance_batch_duration_seconds_count{category="pings"} 2`)
		assert.Contains(t, output, `echo_maintenance_cycles_total{outcome="deferred"} 1`)
	})
}
