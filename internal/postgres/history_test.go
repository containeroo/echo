package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOperationalHistory(t *testing.T) {
	t.Parallel()

	t.Run("records starts failures and recovery", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "History"))
		m := createSignal(
			t,
			s,
			ctx,
			signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour},
		)
		require.NoError(t, s.Ping(ctx, m.ID, ""))
		require.NoError(t, s.Fail(ctx, m.ID, ""))
		require.NoError(t, s.Fail(ctx, m.ID, ""))
		require.NoError(t, s.Ping(ctx, m.ID, ""))

		page, err := s.History(ctx, signal.HistoryQuery{Kind: "significant", SignalID: m.ID})
		require.NoError(t, err)
		require.Len(t, page.Entries, 5)
		assert.Equal(t, signal.EventRestored, page.Entries[0].Kind)
		assert.NotNil(t, page.Entries[0].OutageStart)
		assert.Equal(t, signal.EventStarted, page.Entries[4].Kind)

		page, err = s.History(ctx, signal.HistoryQuery{Kind: "ping", SignalID: m.ID})
		require.NoError(t, err)
		require.Len(t, page.Entries, 1)
	})

	t.Run("exhausts and retries without losing attempts", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Delivery"))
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
		for range signal.DefaultMaxAttempts {
			_, err := s.db.Exec(ctx, `UPDATE deliveries SET next_attempt = now() - interval '1 second'`)
			require.NoError(t, err)

			result, err := signal.DeliverNext(ctx, s, func(context.Context, signal.Receiver, signal.Event) error {
				return &signal.HTTPDeliveryError{StatusCode: 503}
			})
			require.NoError(t, err)
			require.True(t, result.Attempted)
			require.Error(t, result.Failure)
		}
		q := signal.HistoryQuery{Kind: "notification", SignalID: m.ID}
		page, err := s.History(ctx, q)
		require.NoError(t, err)
		require.Len(t, page.Entries, 1)

		filter := signal.HistoryQuery{Kind: signal.HistoryNotifications, ReceiverID: r.ID}
		byReceiver, err := s.History(ctx, filter)
		require.NoError(t, err)
		require.Equal(t, page.Entries, byReceiver.Entries)

		filter.ReceiverID = "another-receiver"
		unrelated, err := s.History(ctx, filter)
		require.NoError(t, err)
		assert.Empty(t, unrelated.Entries)

		d := page.Entries[0]

		assert.Equal(t, signal.DeliveryExhausted, d.Status)
		assert.True(t, d.CanRetry)
		assert.Contains(t, d.Reason, "503")
		require.Len(t, d.Attempts, signal.DefaultMaxAttempts)

		other := scoped(t, "admin", createGroup(t, s, "Other"))
		assert.ErrorIs(t, s.RetryDelivery(other, d.ID), signal.ErrRetryUnavailable)
		require.NoError(t, s.RetryDelivery(ctx, d.ID))
		assert.ErrorIs(t, s.RetryDelivery(ctx, d.ID), signal.ErrRetryUnavailable)

		result, err := signal.DeliverNext(ctx, s, func(context.Context, signal.Receiver, signal.Event) error {
			return nil
		})
		require.NoError(t, err)
		require.True(t, result.Attempted)
		require.NoError(t, result.Failure)

		page, err = s.History(ctx, q)
		require.NoError(t, err)
		require.Len(t, page.Entries, 1)
		assert.Equal(t, d.ID, page.Entries[0].ID)
		assert.Equal(t, signal.DeliveryDelivered, page.Entries[0].Status)
		assert.Equal(t, signal.DefaultMaxAttempts+1, page.Entries[0].AttemptCount)
		assert.Len(t, page.Entries[0].Attempts, signal.DefaultMaxAttempts+1)
	})

	t.Run("paginates timestamp ties without repeating events", func(t *testing.T) {
		t.Parallel()

		const count = signal.HistoryPageSize + 1
		s, ctx, signalID := newRingSignal(t, count)
		writeTiedPings(t, s, ctx, signalID, time.Now().UTC(), count)

		q := signal.HistoryQuery{
			Kind:     "ping",
			SignalID: signalID,
			Search:   "backup",
		}
		page, err := s.History(ctx, q)
		require.NoError(t, err)
		require.Len(t, page.Entries, signal.HistoryPageSize)
		require.NotEmpty(t, page.Next)

		q.Before, err = signal.ParseHistoryCursor(page.Next)
		require.NoError(t, err)

		older, err := s.History(ctx, q)
		require.NoError(t, err)
		require.Len(t, older.Entries, 1)
		assert.Less(t, older.Entries[0].ID, page.Entries[len(page.Entries)-1].ID)
		assert.Empty(t, older.Next)
	})

	t.Run("calculates availability only within measured coverage", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Availability"))
		m := createSignal(
			t,
			s,
			ctx,
			signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour},
		)
		unknown, err := s.Availability(ctx, m.ID)
		require.NoError(t, err)
		assert.False(t, unknown.Measured())

		_, err = s.db.Exec(
			ctx,
			`
UPDATE signal_state
SET history_since = now() - interval '4 hours',
    last_ping = now()
WHERE id = $1
`,
			m.ID,
		)
		require.NoError(t, err)

		_, err = s.db.Exec(
			ctx,
			`
INSERT INTO signal_events (signal_id, kind, occurred_at, outage_start)
VALUES ($1, 'restored', now() - interval '2 hours', now() - interval '3 hours')
`,
			m.ID,
		)
		require.NoError(t, err)

		a, err := s.Availability(ctx, m.ID)
		require.NoError(t, err)
		assert.True(t, a.Measured())
		assert.InDelta(t, 75, a.Percent, 0.1)
		require.Len(t, a.Days, 30)
		assert.Nil(t, a.Days[0].Percent)
		assert.NotNil(t, a.Days[29].Percent)
		assert.Equal(t, 3600.0, a.Days[29].LongestSeconds)
		assert.Equal(t, 3600.0, a.Days[29].DownSeconds)
	})
}

func TestActivityWindow(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Activity"))
	record := createSignal(t, s, ctx, signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour})
	end := time.Now().UTC().Truncate(time.Microsecond)
	window := signal.ActivityWindow{From: end.Add(-time.Hour), Until: end}

	_, err := s.db.Exec(ctx, `
INSERT INTO signal_events (signal_id,kind,occurred_at,reason)
VALUES ($1, 'ping', $2, ''),
       ($1, 'failure', $2, 'Reported failure'),
       ($1, 'missing', $2, 'Reported failure'),
       ($1, 'missing', $2, 'Ping deadline exceeded'),
       ($1, 'ping', $3, '')
`, record.ID, window.From, window.Until)
	require.NoError(t, err)

	counts, err := s.ActivityCounts(ctx, record.ID, window)
	require.NoError(t, err)
	assert.Equal(t, new(int64(1)), counts.Pings)
	assert.Equal(t, new(int64(1)), counts.Failures)
	assert.Equal(t, new(int64(1)), counts.Deadlines)

	page, err := s.History(ctx, signal.HistoryQuery{SignalID: record.ID, Kind: "all", Window: &window})
	require.NoError(t, err)
	require.Len(t, page.Entries, 4)
	for _, entry := range page.Entries {
		assert.True(t, window.From.Equal(entry.At))
	}

	_, err = s.db.Exec(ctx, "UPDATE maintenance_status SET pruned_ping_events = 1 WHERE singleton")
	require.NoError(t, err)

	trimmed, err := s.ActivityCounts(ctx, record.ID, window)
	require.NoError(t, err)
	assert.Nil(t, trimmed.Pings)
	assert.Equal(t, counts.Failures, trimmed.Failures)
}
