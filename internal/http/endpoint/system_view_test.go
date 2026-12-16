package endpoint

import (
	"math"
	"testing"

	"github.com/containeroo/echo/internal/system"
	"github.com/stretchr/testify/assert"
)

func TestFormatSystemValue(t *testing.T) {
	t.Parallel()

	t.Run("process start time", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "2026-12-16 14:56:45 UTC", formatSystemValue("process_start_time_seconds", 1797433005))
		assert.Equal(t, "—", formatSystemValue("process_start_time_seconds", math.MaxFloat64))
	})

	t.Run("memory", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "38.7 MiB", formatSystemValue("process_resident_memory_bytes", 40583168))
		assert.Equal(t, "10.5 MiB", formatSystemValue("go_memstats_alloc_bytes", 11034872))
		assert.Equal(t, "0 B", formatSystemValue("go_memstats_alloc_bytes", 0))
		assert.Equal(t, "1.0 GiB", formatSystemValue("go_memstats_alloc_bytes", 1<<30))
	})

	t.Run("CPU time", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "86.05 ms", formatSystemValue("process_cpu_seconds_total", 0.086049))
		assert.Equal(t, "<0.01 ms", formatSystemValue("process_cpu_seconds_total", 0.000001))
		assert.Equal(t, "0 s", formatSystemValue("process_cpu_seconds_total", 0))
		assert.Equal(t, "1h2m3s", formatSystemValue("process_cpu_seconds_total", 3723))
	})

	t.Run("counters and gauges", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "37", formatSystemValue("go_goroutines", 37))
		assert.Equal(t, "1000000000", formatSystemValue("echo_signal_reports_total", 1e9))
		assert.Equal(t, "1.25", formatSystemValue("unknown_metric", 1.25))
	})

	t.Run("leadership", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "Leader", formatSystemValue("echo_worker_leader", 1))
		assert.Equal(t, "Not leader", formatSystemValue("echo_worker_leader", 0))
	})

	t.Run("non-finite values", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "—", formatSystemValue("go_goroutines", math.NaN()))
		assert.Equal(t, "—", formatSystemValue("go_goroutines", math.Inf(1)))
		assert.Equal(t, "—", formatSystemValue("go_goroutines", math.Inf(-1)))
	})
}

func TestNewSystemSampleView(t *testing.T) {
	t.Parallel()

	t.Run("preserves raw identity and dimensions", func(t *testing.T) {
		t.Parallel()

		sample := system.Sample{
			Name:   "echo_signal_reports_total",
			Labels: map[string]string{"kind": "ping", "source": "test"},
			Value:  1e9,
		}

		view := newSystemSampleView(sample)

		assert.Equal(t, `echo_signal_reports_total{kind="ping",source="test"}`, view.Name)
		assert.Equal(t, "Signal reports (kind: ping, source: test)", view.Label)
		assert.Equal(t, "1000000000", view.Value)
		assert.Equal(t, float64(1e9), sample.Value)
		assert.Equal(t, map[string]string{"kind": "ping", "source": "test"}, sample.Labels)
	})

	t.Run("worker leadership label", func(t *testing.T) {
		t.Parallel()

		view := newSystemSampleView(system.Sample{Name: "echo_worker_leader", Value: 1})

		assert.Equal(t, "Worker leadership", view.Label)
		assert.Equal(t, "Leader", view.Value)
	})

	t.Run("notification outcomes label", func(t *testing.T) {
		t.Parallel()

		view := newSystemSampleView(system.Sample{Name: "echo_delivery_outcomes_total", Value: 42})

		assert.Equal(t, "Notification outcomes", view.Label)
		assert.Equal(t, "echo_delivery_outcomes_total", view.Name)
	})

	t.Run("unknown metric retains its original name", func(t *testing.T) {
		t.Parallel()

		view := newSystemSampleView(system.Sample{Name: "unknown_metric", Value: 42})

		assert.Equal(t, "unknown_metric", view.Name)
		assert.Equal(t, "unknown_metric", view.Label)
		assert.Equal(t, "42", view.Value)
	})
}
