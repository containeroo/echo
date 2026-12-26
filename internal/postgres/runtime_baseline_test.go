package postgres

import (
	"testing"
	"time"
	"uuid"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResetRuntimeBaseline(t *testing.T) {
	t.Parallel()

	t.Run("learns exclusively from new runs without rewriting historical comparisons", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Baseline reset"))
		receiver := createReceiver(t, s, ctx, signal.Receiver{Name: "Ops", Kind: signal.ReceiverWebhook})
		m := createSignal(t, s, ctx, signal.SaveRequest{
			Title:         "Backup",
			ExpectedEvery: time.Hour,
			Degradation:   signal.DegradationPolicy{Percent: 50, Consecutive: 1},
			Receivers:     []string{receiver.ID},
		})
		seedRuntimeSamples(t, s, ctx, m.ID, 10)
		old := reportMeasuredRuntime(t, s, ctx, m.ID, 75*time.Second)
		running := uuid.NewV7().String()
		reportRun(t, s, ctx, m.ID, "", "start", running)
		current, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		require.True(t, current.RuntimeDegraded)

		require.NoError(t, s.ResetRuntimeBaseline(ctx, m.ID))
		current, err = s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.False(t, current.RuntimeDegraded)
		assert.Equal(t, signal.Active, current.Status)
		assert.Equal(t, m.Degradation, current.Degradation)
		var oldBaseline *int64
		var anomaly bool
		require.NoError(t, s.db.QueryRow(ctx, `
SELECT runtime_baseline_ns, runtime_anomaly FROM signal_runs WHERE signal_id = $1 AND run_id = $2::uuid
`, m.ID, old).Scan(&oldBaseline, &anomaly))
		require.NotNil(t, oldBaseline)
		assert.Equal(t, int64(30*time.Second), *oldBaseline)
		assert.True(t, anomaly)

		// Completing a run that existed at reset must not seed or evaluate the new baseline.
		reportRun(t, s, ctx, m.ID, "", "0", running)
		for range signal.RuntimeBaselineMinimum {
			rid := reportMeasuredRuntime(t, s, ctx, m.ID, 75*time.Second)
			var baseline *int64
			require.NoError(t, s.db.QueryRow(ctx, `
SELECT runtime_baseline_ns FROM signal_runs WHERE signal_id = $1 AND run_id = $2::uuid
`, m.ID, rid).Scan(&baseline))
			assert.Nil(t, baseline)
		}
		newRun := reportMeasuredRuntime(t, s, ctx, m.ID, 75*time.Second)
		var baseline *int64
		require.NoError(t, s.db.QueryRow(ctx, `
SELECT runtime_baseline_ns, runtime_anomaly FROM signal_runs WHERE signal_id = $1 AND run_id = $2::uuid
`, m.ID, newRun).Scan(&baseline, &anomaly))
		require.NotNil(t, baseline)
		assert.InDelta(t, float64(75*time.Second), float64(*baseline), float64(time.Second))
		assert.False(t, anomaly)
		assert.Equal(t, []signal.EventKind{signal.EventRuntimeDegraded}, runtimeNotificationKinds(t, s, ctx, m.ID))
		var resets, queued int
		require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signal_events WHERE signal_id = $1 AND kind = 'runtime_baseline_reset'`, m.ID).Scan(&resets))
		require.NoError(t, s.db.QueryRow(ctx, `
SELECT count(*) FROM deliveries d JOIN signal_events e ON e.id = d.event_id
WHERE e.signal_id = $1 AND e.kind = 'runtime_baseline_reset'
`, m.ID).Scan(&queued))
		assert.Equal(t, 1, resets)
		assert.Zero(t, queued)
		reportMeasuredRuntime(t, s, ctx, m.ID, 120*time.Second)
		current, err = s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.True(t, current.RuntimeDegraded)
	})

	t.Run("rejects viewers, unrelated groups and disabled detection", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		id := createGroup(t, s, "Permissions")
		ctx := scoped(t, "admin", id)
		m := createSignal(t, s, ctx, signal.SaveRequest{
			Title: "Backup", ExpectedEvery: time.Hour,
			Degradation: signal.DegradationPolicy{Percent: 50},
		})
		require.NoError(t, s.CreateLocalUser(ctx, "viewer", "hash"))
		require.NoError(t, s.SetMembership(ctx, "admin", id, "viewer", group.Viewer))
		require.ErrorIs(t, s.ResetRuntimeBaseline(scoped(t, "viewer", id), m.ID), group.ErrForbidden)
		require.ErrorIs(t, s.ResetRuntimeBaseline(scoped(t, "admin", createGroup(t, s, "Other")), m.ID), signal.ErrUnknown)
		disabled := createSignal(t, s, ctx, signal.SaveRequest{Title: "Disabled", ExpectedEvery: time.Hour})
		require.ErrorIs(t, s.ResetRuntimeBaseline(ctx, disabled.ID), signal.ErrInvalid)
	})
}
