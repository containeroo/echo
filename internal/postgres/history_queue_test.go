package postgres

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestQueuedAvailability(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Coverage"))
	m := createSignal(t, s, ctx, signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour})
	s.maintenancePolicy.EventHistoryLimit = 1
	s.maintenancePolicy.PauseHistoryLimit = 1
	_, err := s.db.Exec(ctx, `
UPDATE signal_state SET history_since = now() - interval '1 day' WHERE id = $1
`, m.ID)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `
INSERT INTO signal_events(signal_id, kind, occurred_at, outage_start) VALUES
    ($1, 'missing', now() - interval '8 hours', NULL),
    ($1, 'restored', now() - interval '6 hours', now() - interval '8 hours'),
    ($1, 'failure', now(), NULL)
`, m.ID)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `
INSERT INTO signal_pauses(signal_id,started_at,ended_at) VALUES
    ($1, now() - interval '5 hours', now() - interval '4 hours'),
    ($1, now() - interval '3 hours', now() - interval '2 hours')
`, m.ID)
	require.NoError(t, err)
	status, err := s.MaintenanceStatus(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 1, status.PendingSignals)
	before, err := s.Availability(ctx, m.ID)
	require.NoError(t, err)
	require.NoError(t, s.RunMaintenance(ctx))
	after, err := s.Availability(ctx, m.ID)
	require.NoError(t, err)
	assert.EqualValues(t, 1, after.Incidents)
	assert.InDelta(t, before.Percent, after.Percent, 0.01)
	var archived int
	require.NoError(t, s.db.QueryRow(ctx, "SELECT count(*) FROM availability_archive WHERE signal_id = $1", m.ID).Scan(&archived))
	assert.Equal(t, 3, archived)
	status, err = s.MaintenanceStatus(ctx)
	require.NoError(t, err)
	assert.Zero(t, status.PendingSignals)
}

func BenchmarkHistoryQueue(b *testing.B) {
	s := testStore(b)
	ctx := b.Context()
	_, err := s.db.Exec(ctx, `
WITH owner AS (
    INSERT INTO groups(name,slug) VALUES ('Benchmark','benchmark') RETURNING id
)
INSERT INTO signals(group_id,title,slug,expected_every_ns,grace_period_ns)
SELECT owner.id, 'Signal ' || n, 'signal-' || n, 86400000000000, 0
FROM owner CROSS JOIN generate_series(1,100000) n
`)
	require.NoError(b, err)
	_, err = s.db.Exec(ctx, "UPDATE maintenance_status SET next_run=now()+interval '1 hour'")
	require.NoError(b, err)
	b.Run("idle", func(b *testing.B) {
		for b.Loop() {
			_, err := s.PollMaintenance(ctx)
			require.NoError(b, err)
		}
	})
	b.Run("prune", func(b *testing.B) {
		conn, err := s.db.Acquire(ctx)
		require.NoError(b, err)
		defer conn.Release()
		for b.Loop() {
			b.StopTimer()
			_, err := conn.Exec(ctx, `
INSERT INTO signal_events(signal_id,kind,occurred_at)
SELECT s.id,'failure',now() FROM (SELECT id FROM signals ORDER BY id LIMIT 100) s
CROSS JOIN generate_series(1,9)
`)
			require.NoError(b, err)
			b.StartTimer()
			_, _, err = pruneQueued(ctx, conn.Conn(), maintenance.Events, 1, retentionBatchSize, limitEventsSQL)
			require.NoError(b, err)
		}
	})
}
