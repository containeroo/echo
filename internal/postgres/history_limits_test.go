package postgres

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHistoryLimits(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "History limits"))
	m := createSignal(t, s, ctx, signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour})
	s.maintenancePolicy.EventHistoryLimit = 1
	s.maintenancePolicy.RunHistoryLimit = 1
	s.maintenancePolicy.PauseHistoryLimit = 1
	s.maintenancePolicy.NotificationHistoryLimit = 1

	// Insert terminal notifications out of event order. The oldest event remains
	// protected by the most recently finished delivery.
	_, err := s.db.Exec(ctx, `
UPDATE signal_state SET history_since = now() - interval '7 days' WHERE id = $1
`, m.ID)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `
WITH events AS (
    INSERT INTO signal_events (signal_id, kind, occurred_at)
    SELECT $1, 'failure', now() - n * interval '1 day' FROM generate_series(1, 4) n
    RETURNING id, occurred_at
)
INSERT INTO notification_deliveries (event_id, receiver_id, receiver_name, receiver_kind, status, finished_at)
SELECT id, 'ops', 'Ops', 'webhook',
       CASE WHEN occurred_at = now() - interval '3 days' THEN 'pending' ELSE 'delivered' END,
       CASE WHEN occurred_at = now() - interval '4 days' THEN now()
            WHEN occurred_at = now() - interval '2 days' THEN now() - interval '1 day' END
FROM events WHERE occurred_at < now() - interval '1 day'
`, m.ID)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `
INSERT INTO signal_runs (signal_id, started_at, finished_at, outcome)
VALUES ($1, NULL, now() - interval '2 days', 'success'),
       ($1, NULL, now() - interval '1 day', 'success'),
       ($1, now(), NULL, 'running')
`, m.ID)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `
INSERT INTO signal_pauses (signal_id, started_at, ended_at)
VALUES ($1, now() - interval '4 hours', now() - interval '3 hours'),
       ($1, now() - interval '2 hours', now() - interval '1 hour'),
       ($1, now(), NULL)
`, m.ID)
	require.NoError(t, err)

	require.NoError(t, s.RequestMaintenance(ctx))
	require.NoError(t, s.RunMaintenance(ctx))

	var events, terminal, pending, runs, active, pauses, open int
	var since time.Time
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT (SELECT count(*) FROM signal_events WHERE signal_id = $1 AND kind = 'failure'),
       (SELECT count(*) FROM notification_deliveries WHERE signal_id = $1 AND finished_at IS NOT NULL),
       (SELECT count(*) FROM notification_deliveries WHERE signal_id = $1 AND status = 'pending'),
       (SELECT count(*) FROM signal_runs WHERE signal_id = $1 AND finished_at IS NOT NULL),
       (SELECT count(*) FROM signal_runs WHERE signal_id = $1 AND outcome = 'running'),
       (SELECT count(*) FROM signal_pauses WHERE signal_id = $1 AND ended_at IS NOT NULL),
       (SELECT count(*) FROM signal_pauses WHERE signal_id = $1 AND ended_at IS NULL),
       history_since
FROM signal_state WHERE id = $1
`, m.ID).Scan(&events, &terminal, &pending, &runs, &active, &pauses, &open, &since))
	assert.Equal(t, 3, events)
	assert.Equal(t, 1, terminal)
	assert.Equal(t, 1, pending)
	assert.Equal(t, 1, runs)
	assert.Equal(t, 1, active)
	assert.Equal(t, 1, pauses)
	assert.Equal(t, 1, open)
	assert.WithinDuration(t, time.Now().Add(-7*24*time.Hour), since, time.Minute)
}
