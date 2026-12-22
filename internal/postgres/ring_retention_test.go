package postgres

import (
	"testing"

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
