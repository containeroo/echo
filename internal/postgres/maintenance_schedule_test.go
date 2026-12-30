package postgres

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNextPingRetentionDelay(t *testing.T) {
	t.Parallel()

	t.Run("productive pass resets to one second", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, time.Second, nextPingRetentionDelay(time.Minute, false, true))
	})
	t.Run("unfinished pass resets to one second", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, time.Second, nextPingRetentionDelay(time.Minute, true, false))
	})
	t.Run("empty passes double delay until capped", func(t *testing.T) {
		t.Parallel()
		delay := time.Second
		for _, expected := range []time.Duration{2, 4, 8, 16, 32, 60, 60} {
			delay = nextPingRetentionDelay(delay, false, false)
			assert.Equal(t, expected*time.Second, delay)
		}
	})
}

func TestAdaptivePingRetention(t *testing.T) {
	t.Parallel()

	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Adaptive retention"))
	m := createSignal(t, s, ctx, signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour})
	s.maintenancePolicy.PingHistoryLimit = 5

	var generalDeadline time.Time
	require.NoError(t, s.db.QueryRow(ctx, `
UPDATE maintenance_status
SET next_run = now() + interval '1 hour', next_ping_run = now(), ping_delay_seconds = 60
WHERE singleton
RETURNING next_run
`).Scan(&generalDeadline))
	_, err := s.db.Exec(ctx, `
INSERT INTO signal_events (signal_id, kind, occurred_at)
SELECT $1, 'ping', now() FROM generate_series(1, 10)
`, m.ID)
	require.NoError(t, err)
	require.NoError(t, s.RunMaintenance(ctx))

	status, err := s.MaintenanceStatus(ctx)
	require.NoError(t, err)
	require.NotNil(t, status.NextPing)
	require.NotNil(t, status.Finished)
	assert.Equal(t, generalDeadline, status.Next)
	assert.Equal(t, time.Second, status.NextPing.Sub(*status.Finished))
	assert.EqualValues(t, 5, status.PrunedPings)
	var floor *time.Time
	require.NoError(t, s.db.QueryRow(ctx, `SELECT history_floor FROM maintenance_status WHERE singleton`).Scan(&floor))
	assert.Nil(t, floor, "count retention must not advance the age-based boundary")

	// A worker restart keeps the adaptive deadline and backoff.
	savedPingDeadline := *status.NextPing
	_, err = s.db.Exec(ctx, "UPDATE maintenance_status SET history_limits = ARRAY[5,1000,1000,500,100]")
	require.NoError(t, err)
	require.NoError(t, s.InitializeMaintenance(ctx))
	status, err = s.MaintenanceStatus(ctx)
	require.NoError(t, err)
	require.NotNil(t, status.NextPing)
	assert.Equal(t, savedPingDeadline, *status.NextPing)

	// Make the count schedule due without sleeping. An empty sweep backs off.
	_, err = s.db.Exec(ctx, `UPDATE maintenance_status SET next_ping_run = now() WHERE singleton`)
	require.NoError(t, err)
	// InitializeMaintenance may shorten the general interval, so read its persisted value first.
	status, err = s.MaintenanceStatus(ctx)
	require.NoError(t, err)
	generalDeadline = status.Next
	require.NoError(t, s.RunMaintenance(ctx))
	status, err = s.MaintenanceStatus(ctx)
	require.NoError(t, err)
	require.NotNil(t, status.NextPing)
	require.NotNil(t, status.Finished)
	assert.Equal(t, generalDeadline, status.Next)
	assert.Equal(t, 2*time.Second, status.NextPing.Sub(*status.Finished))
	assert.EqualValues(t, 5, status.PrunedPings)

	// General housekeeping can run without resetting an independent future ping deadline.
	var pingDeadline time.Time
	require.NoError(t, s.db.QueryRow(ctx, `
UPDATE maintenance_status
SET next_run = now(), next_ping_run = now() + interval '1 minute'
WHERE singleton
RETURNING next_ping_run
`).Scan(&pingDeadline))
	require.NoError(t, s.RunMaintenance(ctx))
	status, err = s.MaintenanceStatus(ctx)
	require.NoError(t, err)
	require.NotNil(t, status.NextPing)
	assert.Equal(t, pingDeadline, *status.NextPing)
	require.NoError(t, s.db.QueryRow(ctx, `SELECT history_floor FROM maintenance_status WHERE singleton`).Scan(&floor))
	assert.Nil(t, floor)
}

func TestAdaptiveRetentionRequestDuringPass(t *testing.T) {
	t.Parallel()

	s := testStore(t)
	ctx := t.Context()
	_, err := s.db.Exec(ctx, `
UPDATE maintenance_status
SET next_run = now() + interval '1 hour', next_ping_run = now()
WHERE singleton
`)
	require.NoError(t, err)
	conn, err := s.db.Acquire(ctx)
	require.NoError(t, err)
	defer conn.Release()
	due, err := s.claimMaintenance(ctx, conn.Conn())
	require.NoError(t, err)
	assert.False(t, due.general)
	assert.True(t, due.pings)

	require.NoError(t, s.RequestMaintenance(ctx))
	require.NoError(t, s.finishMaintenance(ctx, conn.Conn(), due, retentionResult{}, nil))
	next, err := s.claimMaintenance(ctx, conn.Conn())
	require.NoError(t, err)
	assert.True(t, next.general)
	assert.True(t, next.pings)
}

func TestAdaptiveRetentionContinuation(t *testing.T) {
	t.Parallel()

	s := testStore(t)
	ctx := t.Context()
	conn, err := s.db.Acquire(ctx)
	require.NoError(t, err)
	defer conn.Release()
	require.NoError(t, s.RequestMaintenance(ctx))
	due, err := s.claimMaintenance(ctx, conn.Conn())
	require.NoError(t, err)
	assert.True(t, due.general)
	assert.True(t, due.pings)

	_, err = conn.Exec(ctx, "UPDATE maintenance_status SET reconcile_after = now() + interval '1 day'")
	require.NoError(t, err)
	// Only the unfinished count sweep should be retried on the short deadline.
	require.NoError(t, s.finishMaintenance(ctx, conn.Conn(), due, retentionResult{pingMore: true}, nil))
	status, err := s.MaintenanceStatus(ctx)
	require.NoError(t, err)
	require.NotNil(t, status.Finished)
	require.NotNil(t, status.NextPing)
	assert.Equal(t, 15*time.Minute, status.Next.Sub(*status.Finished))
	assert.Equal(t, time.Second, status.NextPing.Sub(*status.Finished))

	// Force the next count deadline due without waiting and simulate a worker restart.
	_, err = s.db.Exec(ctx, `UPDATE maintenance_status SET next_ping_run = now() WHERE singleton`)
	require.NoError(t, err)
	next, err := s.claimMaintenance(ctx, conn.Conn())
	require.NoError(t, err)
	assert.False(t, next.general)
	assert.True(t, next.pings)
	assert.Equal(t, time.Second, next.pingDelay)

	// An interrupted running pass leaves its claimed deadline due for a successor.
	require.NoError(t, s.InitializeMaintenance(ctx))
	reclaimed, err := s.claimMaintenance(ctx, conn.Conn())
	require.NoError(t, err)
	assert.Equal(t, next, reclaimed)
}

func TestDisabledAdaptiveRetention(t *testing.T) {
	t.Parallel()

	s := testStore(t)
	ctx := t.Context()
	s.maintenancePolicy.PingHistoryLimit = 0
	_, err := s.db.Exec(ctx, `
UPDATE maintenance_status
SET next_run = now() + interval '1 hour', next_ping_run = now(), ping_delay_seconds = 1
WHERE singleton
`)
	require.NoError(t, err)
	require.NoError(t, s.RunMaintenance(ctx))
	status, err := s.MaintenanceStatus(ctx)
	require.NoError(t, err)
	assert.Nil(t, status.NextPing)
	assert.Nil(t, status.Started)
	require.NoError(t, s.InitializeMaintenance(ctx))
	var next *time.Time
	var seconds int
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT next_ping_run, ping_delay_seconds FROM maintenance_status WHERE singleton
`).Scan(&next, &seconds))
	assert.Nil(t, next)
	assert.Equal(t, 60, seconds)
}

func TestMaintenanceRequestPreservesWorkerPolicy(t *testing.T) {
	t.Parallel()

	t.Run("requesting process cannot disable the ping schedule", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := t.Context()
		_, err := s.db.Exec(ctx, `
UPDATE maintenance_status
SET next_run = now() + interval '1 hour', next_ping_run = now() + interval '1 hour'
WHERE singleton
`)
		require.NoError(t, err)

		s.maintenancePolicy.PingHistoryLimit = 0
		require.NoError(t, s.RequestMaintenance(ctx))

		var generalDue, pingDue bool
		err = s.db.QueryRow(ctx, `
SELECT next_run <= now(), coalesce(next_ping_run <= now(), false)
FROM maintenance_status WHERE singleton
`).Scan(&generalDue, &pingDue)
		require.NoError(t, err)
		assert.True(t, generalDue)
		assert.True(t, pingDue)
	})

	t.Run("requesting process cannot enable the ping schedule", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := t.Context()

		require.NoError(t, s.RequestMaintenance(ctx))

		var next *time.Time
		err := s.db.QueryRow(ctx, `
SELECT next_ping_run FROM maintenance_status WHERE singleton
`).Scan(&next)
		require.NoError(t, err)
		assert.Nil(t, next)
	})
}

func TestMaintenanceBacklog(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := t.Context()
	conn, err := s.db.Acquire(ctx)
	require.NoError(t, err)
	defer conn.Release()

	due := maintenanceDue{general: true, pings: true}
	require.NoError(t, s.finishMaintenance(ctx, conn.Conn(), due, retentionResult{pendingGeneral: 2, pingMore: true}, nil))
	require.NoError(t, s.RequestMaintenance(ctx))
	due, err = s.claimMaintenance(ctx, conn.Conn())
	require.NoError(t, err)
	assert.True(t, due.catchingUp)

	require.NoError(t, s.finishMaintenance(ctx, conn.Conn(), maintenanceDue{general: true}, retentionResult{}, nil))
	status, err := s.MaintenanceStatus(ctx)
	require.NoError(t, err)
	assert.NotNil(t, status.LastCleanup)
	assert.Zero(t, status.PendingGeneral)
	assert.True(t, status.PendingPings)
}
