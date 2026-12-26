package postgres

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/require"
)

func TestPingCapacityRollout(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := t.Context()
	s.maintenancePolicy.PingHistoryLimit = 500
	require.NoError(t, s.InitializeMaintenance(ctx))
	require.NoError(t, s.InitializeMaintenance(ctx))

	s.maintenancePolicy.PingHistoryLimit = 1000
	require.ErrorContains(t, s.InitializeMaintenance(ctx), "increase --ping-history-revision")
	s.maintenancePolicy.PingHistoryRevision = 1
	require.NoError(t, s.InitializeMaintenance(ctx))
	require.NoError(t, s.InitializeMaintenance(ctx))

	// During a rollout the old pod may still be polling for cleanup work.
	s.maintenancePolicy.PingHistoryRevision = 0
	s.maintenancePolicy.PingHistoryLimit = 500
	require.ErrorContains(t, s.InitializeMaintenance(ctx), "database revision 1")
	require.NoError(t, s.RequestMaintenance(ctx))
	conn, err := s.db.Acquire(ctx)
	require.NoError(t, err)
	defer conn.Release()
	due, err := s.claimMaintenance(ctx, conn.Conn())
	require.NoError(t, err)
	require.False(t, due.general || due.pings)

	// Older binaries update capacity without changing the revision.
	_, err = conn.Exec(ctx, "UPDATE maintenance_status SET ping_capacity=500 WHERE singleton")
	require.ErrorContains(t, err, "higher ping history revision")
	var limit int
	require.NoError(t, conn.QueryRow(ctx, "SELECT ping_capacity FROM maintenance_status WHERE singleton").Scan(&limit))
	require.Equal(t, 1000, limit)
}

func TestPingCapacityRevisionOnly(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := t.Context()
	require.NoError(t, s.InitializeMaintenance(ctx))
	_, err := s.db.Exec(ctx, "UPDATE maintenance_status SET ping_age_slot=3 WHERE singleton")
	require.NoError(t, err)

	s.maintenancePolicy.PingHistoryRevision = 2
	require.NoError(t, s.InitializeMaintenance(ctx))
	var slot int
	require.NoError(t, s.db.QueryRow(ctx, "SELECT ping_age_slot FROM maintenance_status WHERE singleton").Scan(&slot))
	require.Equal(t, 3, slot)
	s.maintenancePolicy.PingHistoryRevision = 1
	require.ErrorContains(t, s.InitializeMaintenance(ctx), "database revision 2")
}

func TestRingResize(t *testing.T) {
	t.Parallel()
	s, ctx, id := newRingSignal(t, 17)
	first := time.Now().UTC().Truncate(time.Microsecond)
	for n := range 20 {
		require.NoError(t, writeRing(ctx, s.db, singlePingSQL, 1, id, first.Add(time.Duration(n)*time.Second), nil))
	}

	s.maintenancePolicy.PingHistoryRevision++
	s.maintenancePolicy.PingHistoryLimit = 7
	require.NoError(t, s.InitializeMaintenance(ctx))
	var retained []int64
	require.NoError(t, s.db.QueryRow(ctx, "SELECT array_agg(id ORDER BY id) FROM signal_activity WHERE kind='ping'").Scan(&retained))
	require.Len(t, retained, 7)

	s.maintenancePolicy.PingHistoryRevision++
	s.maintenancePolicy.PingHistoryLimit = 0
	require.NoError(t, s.InitializeMaintenance(ctx))
	var ids []int64
	var oldest time.Time
	require.NoError(t, s.db.QueryRow(ctx, "SELECT array_agg(id ORDER BY id), min(occurred_at) FROM signal_activity WHERE kind='ping'").Scan(&ids, &oldest))
	require.Equal(t, retained, ids)
	require.True(t, oldest.Equal(first.Add(13*time.Second)))
}

func TestRingPartialExpiry(t *testing.T) {
	t.Parallel()
	s, ctx, id := newRingSignal(t, 7)
	cutoff := time.Now().UTC().Truncate(time.Microsecond)
	require.NoError(t, writeRing(ctx, s.db, singlePingSQL, 1, id, cutoff.Add(-time.Second), nil))
	require.NoError(t, writeRing(ctx, s.db, singlePingSQL, 1, id, cutoff, nil))

	conn, err := s.db.Acquire(ctx)
	require.NoError(t, err)
	defer conn.Release()
	_, err = s.expireRingStep(ctx, conn.Conn(), cutoff)()
	require.NoError(t, err)

	var stamps []time.Time
	require.NoError(t, conn.QueryRow(ctx, "SELECT timestamps FROM signal_pings WHERE signal_id=$1", id).Scan(&stamps))
	require.Len(t, stamps, 1)
	require.True(t, stamps[0].Equal(cutoff))
}

func TestRingInactiveSignal(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Expiry"))
	m := createSignal(t, s, ctx, signal.SaveRequest{Title: "Inactive", ExpectedEvery: time.Hour})
	s.maintenancePolicy.PingHistoryLimit = 0
	require.NoError(t, s.InitializeMaintenance(ctx))
	now := time.Now().UTC().Truncate(time.Microsecond)
	old := now.Add(-s.maintenancePolicy.HistoryRetention - time.Hour)
	require.NoError(t, writeRing(ctx, s.db, singlePingSQL, 1, m.ID, old, nil))
	require.NoError(t, s.RequestMaintenance(ctx))
	require.NoError(t, s.RunMaintenance(ctx))

	var chunks int
	require.NoError(t, s.db.QueryRow(ctx, "SELECT count(*) FROM signal_pings WHERE signal_id=$1", m.ID).Scan(&chunks))
	require.Zero(t, chunks)

	// The first success restores the overdue signal. Only the next is ordinary.
	require.NoError(t, s.Ping(ctx, m.ID, ""))
	require.Equal(t, []string{"missing", "restored"}, failureEventKinds(t, s, ctx, m.ID))
	require.NoError(t, s.Ping(ctx, m.ID, ""))
	page, err := s.History(ctx, signal.HistoryQuery{Kind: "ping", SignalID: m.ID})
	require.NoError(t, err)
	require.Len(t, page.Entries, 1)
}
