package metrics

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// schedulerQueueFixture supplies deterministic scheduler storage results.
type schedulerQueueFixture struct {
	// SchedulerStore supplies unused operations.
	signal.SchedulerStore
	// processed is the count returned by deadline processing.
	processed int
	// err simulates a storage failure.
	err error
}

// MarkMissing returns the configured transaction outcome.
func (f *schedulerQueueFixture) MarkMissing(context.Context) (int, error) { return f.processed, f.err }

// NextSignalDeadline returns a fixed deadline result.
func (f *schedulerQueueFixture) NextSignalDeadline(context.Context) (time.Time, error) {
	return time.Time{}, f.err
}

func TestSchedulerMetrics(t *testing.T) {
	t.Parallel()
	t.Run("records completed cycles and bounded consumed wakeups", func(t *testing.T) {
		t.Parallel()
		r := NewRegistry(true, "test", nil)
		observer := r.SchedulerObserver()
		require.NotNil(t, observer)
		observer.RecordSchedulerCycle(time.Millisecond, nil)
		observer.RecordSchedulerCycle(2*time.Millisecond, errors.New("private error"))
		observer.RecordSchedulerWake(signal.WakeNotification)
		observer.RecordSchedulerWake(signal.WakeDeadline)
		observer.RecordSchedulerWake(signal.WakeRetry)
		observer.RecordSchedulerWake(signal.WakeCanceled)
		observer.RecordSchedulerWake(signal.SchedulerWake("private-id"))
		output := scrape(t, r)
		assert.Contains(t, output, `echo_scheduler_cycles_total{outcome="success"} 1`)
		assert.Contains(t, output, `echo_scheduler_cycles_total{outcome="error"} 1`)
		assert.Contains(t, output, "echo_scheduler_cycle_duration_seconds_count 2")
		assert.Contains(t, output, `echo_scheduler_wakeups_total{reason="notification"} 1`)
		assert.Contains(t, output, `echo_scheduler_wakeups_total{reason="deadline"} 1`)
		assert.Contains(t, output, `echo_scheduler_wakeups_total{reason="retry"} 1`)
		assert.NotContains(t, output, "private-id")
		assert.NotContains(t, output, `reason="canceled"`)
	})
	t.Run("only committed deadline processing contributes to signal count", func(t *testing.T) {
		t.Parallel()
		r := NewRegistry(true, "test", nil)
		fixture := &schedulerQueueFixture{processed: 3}
		queue := r.InstrumentScheduler(fixture)
		count, err := queue.MarkMissing(t.Context())
		require.NoError(t, err)
		assert.Equal(t, 3, count)
		_, err = queue.NextSignalDeadline(t.Context())
		require.NoError(t, err)
		fixture.err = errors.New("storage failure")
		_, err = queue.MarkMissing(t.Context())
		require.ErrorIs(t, err, fixture.err)
		_, err = queue.NextSignalDeadline(t.Context())
		require.ErrorIs(t, err, fixture.err)
		output := scrape(t, r)
		assert.Contains(t, output, "echo_scheduler_processed_signals_total 3")
		assert.Contains(t, output, "echo_scheduler_process_duration_seconds_count 2")
		assert.Contains(t, output, "echo_scheduler_deadline_query_duration_seconds_count 2")
	})
	t.Run("disabled registry skips scheduler instrumentation", func(t *testing.T) {
		t.Parallel()
		r := NewRegistry(false, "test", nil)
		assert.Nil(t, r.SchedulerObserver())
		assert.Nil(t, r.scheduler)
		r.RecordSchedulerCycle(time.Millisecond, nil)
		r.RecordSchedulerWake(signal.WakeNotification)
	})
}
