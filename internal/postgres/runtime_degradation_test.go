package postgres

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"testing"
	"testing/fstest"
	"time"
	"uuid"

	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRuntimeDegradation(t *testing.T) {
	t.Parallel()

	t.Run("successful completions alert and recover independently of health", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Degradation"))
		receiver := createReceiver(t, s, ctx, signal.Receiver{Name: "Ops", Kind: signal.ReceiverWebhook})
		m := createSignal(t, s, ctx, signal.SaveRequest{
			Title:         "Backup",
			ExpectedEvery: time.Hour,
			Degradation:   signal.DegradationPolicy{Percent: 50, Minimum: 10 * time.Second, Consecutive: 3},
			Receivers:     []string{receiver.ID},
		})
		assert.Equal(t, 50, m.Degradation.Percent)
		seedRuntimeSamples(t, s, ctx, m.ID, 9)
		// A failure and completion without start must not contribute to the ten required samples.
		_, err := s.db.Exec(ctx, `
INSERT INTO signal_runs (signal_id, run_id, started_at, finished_at, outcome, exit_code)
VALUES ($1, gen_random_uuid(), now() - interval '5 minutes', now() - interval '1 minute', 'failed', 1),
       ($1, gen_random_uuid(), NULL, now() - interval '1 minute', 'success', 0)
`, m.ID)
		require.NoError(t, err)
		first := reportMeasuredRuntime(t, s, ctx, m.ID, 30*time.Second)
		var baseline *int64
		require.NoError(t, s.db.QueryRow(ctx, `SELECT runtime_baseline_ns FROM signal_runs WHERE signal_id=$1 AND run_id=$2::uuid`, m.ID, first).Scan(&baseline))
		assert.Nil(t, baseline)
		for range 2 {
			reportMeasuredRuntime(t, s, ctx, m.ID, 75*time.Second)
			current, err := s.Signal(ctx, m.ID)
			require.NoError(t, err)
			assert.False(t, current.RuntimeDegraded)
			assert.Equal(t, signal.Active, current.Status)
		}
		slow := reportMeasuredRuntime(t, s, ctx, m.ID, 75*time.Second)
		reportRun(t, s, ctx, m.ID, "", "0", slow) // correlated replay cannot duplicate the streak or event.
		require.NoError(t, s.Ping(ctx, m.ID, "")) // ordinary ping is not a runtime measurement.
		current, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.True(t, current.RuntimeDegraded)
		assert.Equal(t, signal.Active, current.Status)
		history, err := s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		require.NotEmpty(t, history.Runs)
		run := history.Runs[0]
		assert.Equal(t, signal.RunSucceeded, run.Outcome)
		assert.True(t, run.RuntimeAnomaly)
		require.NotNil(t, run.RuntimeBaseline)
		assert.Equal(t, 30*time.Second, *run.RuntimeBaseline)
		require.NotEmpty(t, history.Points)
		assert.True(t, history.Points[len(history.Points)-1].RuntimeAnomaly)
		assert.Equal(t, run.RuntimeBaseline, history.Points[len(history.Points)-1].RuntimeBaseline)
		// Even after all thirty rolling samples are slow, an unchanged slowdown is not recovery.
		for range signal.RuntimeBaselineWindow {
			reportMeasuredRuntime(t, s, ctx, m.ID, 75*time.Second)
		}
		current, err = s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.True(t, current.RuntimeDegraded)
		assert.Equal(t, []signal.EventKind{signal.EventRuntimeDegraded}, runtimeNotificationKinds(t, s, ctx, m.ID))
		reportMeasuredRuntime(t, s, ctx, m.ID, 30*time.Second)
		reportMeasuredRuntime(t, s, ctx, m.ID, 30*time.Second)
		current, err = s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.False(t, current.RuntimeDegraded)
		assert.Equal(t, signal.Active, current.Status)
		assert.Equal(t, []signal.EventKind{signal.EventRuntimeDegraded, signal.EventRuntimeRecovered}, runtimeNotificationKinds(t, s, ctx, m.ID))
		kinds := make([]signal.EventKind, 0, 2)
		for {
			result, err := signal.DeliverNext(ctx, s, func(_ context.Context, _ signal.Receiver, event signal.Event) error {
				kinds = append(kinds, event.Kind)
				assert.Nil(t, event.OutageStart)
				assert.Contains(t, event.Reason, "comparison baseline")
				return nil
			})
			require.NoError(t, err)
			if !result.Attempted {
				break
			}
		}
		assert.Equal(t, []signal.EventKind{signal.EventRuntimeDegraded, signal.EventRuntimeRecovered}, kinds)
	})

	t.Run("disabled policy and policy replacement do not invent alerts", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Disabled degradation"))
		m := createSignal(t, s, ctx, signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour})
		seedRuntimeSamples(t, s, ctx, m.ID, 10)
		run := reportMeasuredRuntime(t, s, ctx, m.ID, time.Minute)
		var baseline *int64
		require.NoError(t, s.db.QueryRow(ctx, `SELECT runtime_baseline_ns FROM signal_runs WHERE signal_id=$1 AND run_id=$2::uuid`, m.ID, run).Scan(&baseline))
		assert.Nil(t, baseline)
		m.Degradation = signal.DegradationPolicy{Percent: 50, Consecutive: 1}
		_, err := s.SaveSignal(ctx, replacementRequest(m))
		require.NoError(t, err)
		reportMeasuredRuntime(t, s, ctx, m.ID, 75*time.Second)
		current, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.True(t, current.RuntimeDegraded)
		current.Title = "Renamed backup"
		_, err = s.SaveSignal(ctx, replacementRequest(current))
		require.NoError(t, err)
		current, err = s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.True(t, current.RuntimeDegraded)
		current.Degradation = signal.DegradationPolicy{}
		_, err = s.SaveSignal(ctx, replacementRequest(current))
		require.NoError(t, err)
		current, err = s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.False(t, current.RuntimeDegraded)
		assert.Equal(t, []signal.EventKind{signal.EventRuntimeDegraded}, runtimeNotificationKinds(t, s, ctx, m.ID))
	})
}

func TestRuntimeDegradationMigration(t *testing.T) {
	t.Parallel()
	source := fstest.MapFS{}
	for _, name := range []string{"001_fresh_baseline.sql", "002_receiver_lease_index.sql", "003_signal_state_hot.sql"} {
		path := "migrations/" + name
		data, err := fs.ReadFile(migrationFiles, path)
		if errors.Is(err, fs.ErrNotExist) {
			t.Skip("historical migration consolidated into baseline")
		}
		require.NoError(t, err)
		source[path] = &fstest.MapFile{Data: data}
	}
	s := testStoreWithMigrations(t, source)
	ctx := t.Context()
	groupID := createGroup(t, s, "Migration")
	var id string
	require.NoError(t, s.db.QueryRow(ctx, `
INSERT INTO signals (group_id,title,slug,expected_every_ns) VALUES ($1,'Old backup','old-backup',$2) RETURNING id
`, groupID, int64(time.Hour)).Scan(&id))
	seedRuntimeSamples(t, s, ctx, id, 10)
	require.NoError(t, s.Migrate(ctx, slog.Default()))
	require.NoError(t, s.Migrate(ctx, slog.Default()))
	current, err := s.Signal(scoped(t, "admin", groupID), id)
	require.NoError(t, err)
	assert.False(t, current.Degradation.Enabled())
	assert.False(t, current.RuntimeDegraded)
	var count int
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signal_runs WHERE signal_id=$1`, id).Scan(&count))
	assert.Equal(t, 10, count)
}

// seedRuntimeSamples inserts preceding measured successes without time-dependent sleeps.
func seedRuntimeSamples(t *testing.T, s *Store, ctx context.Context, id string, count int) {
	t.Helper()
	_, err := s.db.Exec(ctx, `
INSERT INTO signal_runs (signal_id,run_id,started_at,finished_at,outcome,exit_code)
SELECT $1,gen_random_uuid(),now() - make_interval(mins => n) - interval '30 seconds',
    now() - make_interval(mins => n),'success',0
FROM generate_series(1,$2::integer) AS n
`, id, count)
	require.NoError(t, err)
}

// reportMeasuredRuntime drives real reports and backdates only the persisted start timestamp.
func reportMeasuredRuntime(t *testing.T, s *Store, ctx context.Context, id string, duration time.Duration) string {
	t.Helper()
	rid := uuid.NewV7().String()
	reportRun(t, s, ctx, id, "", "start", rid)
	_, err := s.db.Exec(ctx, `
UPDATE signal_runs SET started_at=clock_timestamp() - ($3::bigint * interval '1 microsecond')
WHERE signal_id=$1 AND run_id=$2::uuid
`, id, rid, duration.Microseconds())
	require.NoError(t, err)
	reportRun(t, s, ctx, id, "", "0", rid)
	return rid
}

// runtimeNotificationKinds reads only the persisted performance transitions.
func runtimeNotificationKinds(t *testing.T, s *Store, ctx context.Context, id string) []signal.EventKind {
	t.Helper()
	rows, err := s.db.Query(ctx, `
SELECT kind FROM signal_events WHERE signal_id=$1 AND kind IN ('runtime_degraded','runtime_recovered') ORDER BY id
`, id)
	require.NoError(t, err)
	kinds, err := pgx.CollectRows(rows, pgx.RowTo[signal.EventKind])
	require.NoError(t, err)
	return kinds
}
