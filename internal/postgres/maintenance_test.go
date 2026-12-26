package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/accounts"
	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMaintenanceRetention(t *testing.T) {
	t.Parallel()

	t.Run("preserves events with pending deliveries and removes expired sessions", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Retention"))
		r := createReceiver(
			t,
			s,
			ctx,
			signal.Receiver{Name: "Retention", Kind: "webhook"},
		)
		m := createSignal(
			t,
			s,
			ctx,
			signal.SaveRequest{Title: "Retention", ExpectedEvery: time.Hour},
		)
		_, err := s.db.Exec(
			ctx,
			`
INSERT INTO signal_events (signal_id, kind, occurred_at)
VALUES (
    $1, 'ping',
    now() - interval '31 days'), ($1, 'missing',
    now() - interval '31 days'), ($1, 'ping',
    now()
)
`,
			m.ID,
		)
		require.NoError(t, err)

		_, err = s.db.Exec(
			ctx,
			`
INSERT INTO deliveries (event_id, receiver_id)
SELECT id, $2
FROM signal_events
WHERE signal_id = $1 AND kind = 'missing'
`,
			m.ID,
			r.ID,
		)
		require.NoError(t, err)

		_, err = s.db.Exec(ctx, `
INSERT INTO sessions (token_hash, username, is_local, expires_at)
VALUES ('expired', 'admin', true, 1)
`)
		require.NoError(t, err)
		require.NoError(t, s.RequestMaintenance(ctx))
		require.NoError(t, s.RunMaintenance(ctx))

		status, err := s.MaintenanceStatus(ctx)
		require.NoError(t, err)
		assert.Equal(t, maintenance.Completed, status.State)
		assert.EqualValues(t, 1, status.Events)
		assert.EqualValues(t, 1, status.Sessions)

		var kept int
		scanErr := s.db.QueryRow(
			ctx,
			`
SELECT count(*)
FROM deliveries
WHERE receiver_id = $1
`,
			r.ID,
		).Scan(&kept)
		require.NoError(t, scanErr)
		assert.Equal(t, 1, kept)
	})

	t.Run("prunes terminal delivery attempts but keeps pending work", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Delivery retention"))
		r := createReceiver(t, s, ctx, signal.Receiver{Name: "Ops", Kind: "webhook"})
		m := createSignal(
			t,
			s,
			ctx,
			signal.SaveRequest{
				Title:         "Backup",
				ExpectedEvery: time.Hour,
				Receivers:     []string{r.ID},
			},
		)
		require.NoError(t, s.Fail(ctx, m.ID, ""))

		result, err := signal.DeliverNext(ctx, s, func(context.Context, signal.Receiver, signal.Event) error {
			return nil
		})
		require.NoError(t, err)
		require.True(t, result.Attempted)
		require.NoError(t, result.Failure)
		require.NoError(t, s.Ping(ctx, m.ID, ""))

		_, err = s.db.Exec(ctx, `
UPDATE notification_deliveries
SET finished_at = now() - interval '31 days'
WHERE status = 'delivered'
`)
		require.NoError(t, err)

		_, err = s.db.Exec(ctx, `
UPDATE signal_events
SET occurred_at = now() - interval '31 days'
`)
		require.NoError(t, err)
		require.NoError(t, s.RequestMaintenance(ctx))
		require.NoError(t, s.RunMaintenance(ctx))

		status, err := s.MaintenanceStatus(ctx)
		require.NoError(t, err)
		assert.EqualValues(t, 1, status.Deliveries)

		var count int
		scanErr := s.db.QueryRow(ctx, `SELECT count(*) FROM delivery_attempts`).Scan(&count)
		require.NoError(t, scanErr)
		assert.Zero(t, count)

		page, err := s.History(ctx, signal.HistoryQuery{Kind: "notification", SignalID: m.ID})
		require.NoError(t, err)
		require.Len(t, page.Entries, 1)
		assert.Equal(t, signal.DeliveryPending, page.Entries[0].Status)
	})
}

func TestRescheduleMaintenance(t *testing.T) {
	t.Parallel()

	s := testStore(t)
	ctx := t.Context()
	store, err := New(
		s.db,
		"0123456789abcdef0123456789abcdef",
		testIconCatalog(t),
		maintenance.Policy{
			HistoryRetention:      maintenance.Retention,
			NotificationRetention: maintenance.Retention,
			Interval:              time.Hour,
		},
		signal.DefaultRetryPolicy(),
	)
	require.NoError(t, err)

	t.Run("shortens the next scheduled interval", func(t *testing.T) {
		_, err := s.db.Exec(ctx, `
UPDATE maintenance_status
SET state = 'scheduled', next_run = now() + interval '2 days'
WHERE singleton
`)
		require.NoError(t, err)
		require.NoError(t, store.InitializeMaintenance(ctx))

		var shortened bool
		require.NoError(t, s.db.QueryRow(ctx, `
SELECT next_run > now() AND next_run <= now() + interval '1 hour'
FROM maintenance_status
WHERE singleton
`).Scan(&shortened))
		assert.True(t, shortened)
	})

	t.Run("does not postpone an overdue run", func(t *testing.T) {
		var previous time.Time
		require.NoError(t, s.db.QueryRow(ctx, `
UPDATE maintenance_status
SET state = 'scheduled', next_run = now() - interval '1 hour'
WHERE singleton
RETURNING next_run
`).Scan(&previous))
		require.NoError(t, store.InitializeMaintenance(ctx))

		status, err := store.MaintenanceStatus(ctx)
		require.NoError(t, err)
		assert.True(t, status.Next.Equal(previous))
	})

	t.Run("preserves a running maintenance deadline", func(t *testing.T) {
		var previous time.Time
		require.NoError(t, s.db.QueryRow(ctx, `
UPDATE maintenance_status
SET state = 'running', next_run = now() + interval '2 days'
WHERE singleton
RETURNING next_run
`).Scan(&previous))
		require.NoError(t, store.InitializeMaintenance(ctx))

		status, err := store.MaintenanceStatus(ctx)
		require.NoError(t, err)
		assert.Equal(t, maintenance.Running, status.State)
		assert.True(t, status.Next.Equal(previous))
	})
}

func TestMaintenanceRequestDoesNotDelete(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := t.Context()
	require.NoError(t, s.CreateSession(ctx, "expired", accounts.User{Name: "admin", Local: true}, time.Now().Add(-time.Hour)))
	require.NoError(t, s.CreateSession(ctx, "valid", accounts.User{Name: "admin", Local: true}, time.Now().Add(time.Hour)))
	_, err := s.LookupSession(ctx, "expired")
	require.ErrorIs(t, err, accounts.ErrNotFound)
	require.NoError(t, s.RunMaintenance(ctx)) // Not due yet.
	require.NoError(t, s.RequestMaintenance(ctx))
	require.NoError(t, s.RequestMaintenance(ctx))
	status, err := s.MaintenanceStatus(ctx)
	require.NoError(t, err)
	assert.Equal(t, maintenance.Scheduled, status.State)
	var count int
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM sessions`).Scan(&count))
	assert.Equal(t, 2, count)
	require.NoError(t, s.RunMaintenance(ctx))
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM sessions`).Scan(&count))
	assert.Equal(t, 1, count)
	_, err = s.LookupSession(ctx, "valid")
	require.NoError(t, err)
}
