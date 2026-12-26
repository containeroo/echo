package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOperationalSnapshot(t *testing.T) {
	t.Parallel()

	t.Run("empty database has zero gauges", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		assert.Equal(t, signal.OperationalSnapshot{}, readOperationalSnapshot(t, s, t.Context()))
	})

	t.Run("tracks queue age lease recovery and cancellation", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Operations"))
		r := createReceiver(t, s, ctx, signal.Receiver{Name: "Ops", Kind: signal.ReceiverWebhook})
		m := createSignal(t, s, ctx, signal.SaveRequest{
			Title:         "Backup",
			ExpectedEvery: time.Hour,
			Receivers:     []string{r.ID},
		})
		require.NoError(t, s.Fail(ctx, m.ID, ""))
		_, err := s.db.Exec(ctx, `UPDATE notification_deliveries SET queued_at = now() - interval '5 minutes'`)
		require.NoError(t, err)
		snapshot := readOperationalSnapshot(t, s, ctx)
		assert.EqualValues(t, 1, snapshot.Signals)
		assert.EqualValues(t, 1, snapshot.Alerting)
		assert.EqualValues(t, 1, snapshot.Pending)
		assert.Zero(t, snapshot.Inflight)
		assert.Zero(t, snapshot.ExpiredLeases)
		assert.GreaterOrEqual(t, snapshot.QueueAgeSeconds, 300.0)
		assert.Zero(t, snapshot.SchedulerLagSeconds)

		first, err := s.ClaimDelivery(ctx)
		require.NoError(t, err)
		require.NotNil(t, first)
		assert.False(t, first.Recovered)
		snapshot = readOperationalSnapshot(t, s, ctx)
		assert.EqualValues(t, 1, snapshot.Pending)
		assert.EqualValues(t, 1, snapshot.Inflight)
		assert.Zero(t, snapshot.ExpiredLeases)

		_, err = s.db.Exec(ctx, `UPDATE deliveries SET lease_expires_at = now() - interval '1 second'`)
		require.NoError(t, err)
		snapshot = readOperationalSnapshot(t, s, ctx)
		assert.Zero(t, snapshot.Inflight)
		assert.EqualValues(t, 1, snapshot.ExpiredLeases)
		second, err := s.ClaimDelivery(ctx)
		require.NoError(t, err)
		require.NotNil(t, second)
		assert.True(t, second.Recovered)
		assert.NotEqual(t, first.Token, second.Token)
		assert.Equal(t, first.Event.DeliveryID, second.Event.DeliveryID)

		result, err := s.CompleteDelivery(ctx, first, nil)
		require.NoError(t, err)
		assert.False(t, result.Attempted)
		result, err = s.CompleteDelivery(ctx, second, nil)
		require.NoError(t, err)
		assert.True(t, result.Attempted)
		snapshot = readOperationalSnapshot(t, s, ctx)
		assert.Zero(t, snapshot.Pending)
		assert.Zero(t, snapshot.Inflight)
		assert.Zero(t, snapshot.ExpiredLeases)
		assert.Zero(t, snapshot.QueueAgeSeconds)
		assert.EqualValues(t, 1, snapshot.Delivered)

		require.NoError(t, s.Ping(ctx, m.ID, ""))
		third, err := s.ClaimDelivery(ctx)
		require.NoError(t, err)
		require.NotNil(t, third)
		assert.False(t, third.Recovered)
		require.NoError(t, s.SetSignalReceiverEnabled(ctx, m.ID, r.ID, false))
		result, err = s.CompleteDelivery(ctx, third, nil)
		require.NoError(t, err)
		assert.False(t, result.Attempted)
		snapshot = readOperationalSnapshot(t, s, ctx)
		assert.Zero(t, snapshot.Pending)
		assert.Zero(t, snapshot.Inflight)
		assert.Zero(t, snapshot.Alerting)
		assert.EqualValues(t, 1, snapshot.Delivered)
		assert.EqualValues(t, 1, snapshot.Cancelled)
	})

	t.Run("retries retain queue age and exhaustion removes pending work", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Retries"))
		r := createReceiver(t, s, ctx, signal.Receiver{Name: "Ops", Kind: signal.ReceiverWebhook})
		m := createSignal(t, s, ctx, signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour, Receivers: []string{r.ID}})
		require.NoError(t, s.Fail(ctx, m.ID, ""))
		_, err := s.db.Exec(ctx, `UPDATE notification_deliveries SET queued_at = now() - interval '2 minutes'`)
		require.NoError(t, err)
		for i := range s.retryPolicy.MaxAttempts {
			_, err := s.db.Exec(ctx, `UPDATE deliveries SET next_attempt = now() - interval '1 second'`)
			require.NoError(t, err)
			claim, err := s.ClaimDelivery(ctx)
			require.NoError(t, err)
			require.NotNil(t, claim)
			assert.False(t, claim.Recovered)
			result, err := s.CompleteDelivery(ctx, claim, errors.New("provider unavailable"))
			require.NoError(t, err)
			require.True(t, result.Attempted)
			snapshot := readOperationalSnapshot(t, s, ctx)
			assert.Zero(t, snapshot.Inflight)
			if i+1 < s.retryPolicy.MaxAttempts {
				assert.EqualValues(t, 1, snapshot.Pending)
				assert.GreaterOrEqual(t, snapshot.QueueAgeSeconds, 120.0)
				assert.Zero(t, snapshot.Exhausted)
				continue
			}
			assert.Zero(t, snapshot.Pending)
			assert.Zero(t, snapshot.QueueAgeSeconds)
			assert.EqualValues(t, 1, snapshot.Exhausted)
		}
	})
}

func TestOperationalSchedulerLag(t *testing.T) {
	t.Parallel()

	t.Run("only overdue active schedules contribute to lag", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Schedules"))
		m := createSignal(t, s, ctx, signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour, StartImmediately: true})
		assert.Zero(t, readOperationalSnapshot(t, s, ctx).SchedulerLagSeconds)
		_, err := s.db.Exec(ctx, `UPDATE signal_state SET armed_at = now() - interval '2 hours', schedule_anchor = now() - interval '2 hours' WHERE id = $1`, m.ID)
		require.NoError(t, err)
		assert.GreaterOrEqual(t, readOperationalSnapshot(t, s, ctx).SchedulerLagSeconds, 3600.0)
		processed, err := s.MarkMissing(ctx)
		require.NoError(t, err)
		assert.Equal(t, 1, processed)
		assert.Zero(t, readOperationalSnapshot(t, s, ctx).SchedulerLagSeconds)
		processed, err = s.MarkMissing(ctx)
		require.NoError(t, err)
		assert.Zero(t, processed)
	})

	t.Run("execution warning and hard deadlines contribute until processed", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Executions"))
		m := createSignal(t, s, ctx, signal.SaveRequest{
			Title:         "Backup",
			ExpectedEvery: time.Hour,
			Limits: signal.ExecutionLimits{
				RuntimeWarning: time.Minute,
				MaxRuntime:     10 * time.Minute,
			},
		})
		reportRun(t, s, ctx, m.ID, "", "start", runA)
		_, err := s.db.Exec(ctx, `UPDATE signal_runs SET started_at = now() - interval '2 minutes', warning_deadline = now() - interval '1 minute' WHERE signal_id = $1`, m.ID)
		require.NoError(t, err)
		assert.GreaterOrEqual(t, readOperationalSnapshot(t, s, ctx).SchedulerLagSeconds, 60.0)
		requireMarkMissing(t, s, ctx)
		assert.Zero(t, readOperationalSnapshot(t, s, ctx).SchedulerLagSeconds)
		_, err = s.db.Exec(ctx, `UPDATE signal_runs SET started_at = now() - interval '11 minutes', deadline = now() - interval '1 minute' WHERE signal_id = $1`, m.ID)
		require.NoError(t, err)
		assert.GreaterOrEqual(t, readOperationalSnapshot(t, s, ctx).SchedulerLagSeconds, 60.0)
		requireMarkMissing(t, s, ctx)
		assert.Zero(t, readOperationalSnapshot(t, s, ctx).SchedulerLagSeconds)
	})

	t.Run("paused signals contribute only their timed resume deadline", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Pauses"))
		m := createSignal(t, s, ctx, signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour, StartImmediately: true})
		require.NoError(t, s.PauseSignal(ctx, m.ID, signal.PauseRequest{Mode: signal.PauseTimed, Duration: time.Hour}))
		_, err := s.db.Exec(ctx, `UPDATE signal_state SET armed_at = now() - interval '3 hours' WHERE id = $1`, m.ID)
		require.NoError(t, err)
		assert.Zero(t, readOperationalSnapshot(t, s, ctx).SchedulerLagSeconds)
		_, err = s.db.Exec(ctx, `UPDATE signal_state SET paused_at = now() - interval '2 hours', pause_until = now() - interval '1 minute' WHERE id = $1`, m.ID)
		require.NoError(t, err)
		_, err = s.db.Exec(ctx, `UPDATE signal_pauses SET started_at = (SELECT paused_at FROM signal_state WHERE id = $1) WHERE signal_id = $1`, m.ID)
		require.NoError(t, err)
		assert.GreaterOrEqual(t, readOperationalSnapshot(t, s, ctx).SchedulerLagSeconds, 60.0)
		requireMarkMissing(t, s, ctx)
		assert.Zero(t, readOperationalSnapshot(t, s, ctx).SchedulerLagSeconds)
	})
}

// readOperationalSnapshot retrieves a consistent database snapshot for assertions.
func readOperationalSnapshot(t *testing.T, s *Store, ctx context.Context) signal.OperationalSnapshot {
	t.Helper()
	snapshot, err := s.OperationalSnapshot(ctx)
	require.NoError(t, err)
	return snapshot
}
