package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOrdinaryDeadlineSnapshots(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Outage snapshots"))
	local := createReceiver(t, s, ctx, signal.Receiver{Name: "Local", Kind: signal.ReceiverWebhook, SkipRestored: true})
	global := createReceiver(t, s, globalScope(t, "admin"), signal.Receiver{Name: "Global", Kind: signal.ReceiverWebhook})
	muted := createReceiver(t, s, ctx, signal.Receiver{Name: "Muted", Kind: signal.ReceiverWebhook})
	skipped := createReceiver(t, s, ctx, signal.Receiver{Name: "Restored only", Kind: signal.ReceiverWebhook, SkipMissing: true})
	interval := createSignal(t, s, ctx, signal.SaveRequest{
		Title:             "Interval",
		ExpectedEvery:     time.Hour,
		GracePeriod:       time.Minute,
		Receivers:         []string{local.ID, global.ID, muted.ID, skipped.ID},
		DisabledReceivers: []string{muted.ID},
	})
	cron := createSignal(t, s, ctx, signal.SaveRequest{
		Title:       "Cron",
		Cron:        "0 * * * *",
		Timezone:    "Europe/Zurich",
		GracePeriod: 2 * time.Minute,
		Receivers:   []string{global.ID},
	})
	armed := createSignal(t, s, ctx, signal.SaveRequest{
		Title:         "Armed without ping",
		ExpectedEvery: time.Hour,
	})
	anchor := time.Now().Add(-3 * time.Hour).Truncate(time.Microsecond)
	_, err := s.db.Exec(ctx, `UPDATE signal_state SET last_ping = $2, schedule_anchor = $3 WHERE id = $1`, interval.ID, anchor, anchor.Add(time.Hour))
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `UPDATE signal_state SET last_ping = $2, cron_due = $3 WHERE id = $1`, cron.ID, anchor, anchor.Add(time.Hour))
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `UPDATE signal_state SET armed_at = $2 WHERE id = $1`, armed.ID, anchor)
	require.NoError(t, err)

	processed, err := s.MarkMissing(ctx)
	require.NoError(t, err)
	require.Equal(t, 3, processed)
	assertDeadlineSnapshot(t, s, ctx, interval.ID, anchor.Add(2*time.Hour), &anchor, []string{local.ID, global.ID})
	assertDeadlineSnapshot(t, s, ctx, cron.ID, anchor.Add(time.Hour), &anchor, []string{global.ID})
	assertDeadlineSnapshot(t, s, ctx, armed.ID, anchor.Add(time.Hour), nil, nil)

	processed, err = s.MarkMissing(ctx)
	require.NoError(t, err)
	assert.Zero(t, processed)
	assert.Equal(t, []string{"missing"}, failureEventKinds(t, s, ctx, interval.ID))
	require.NoError(t, s.Ping(ctx, interval.ID, ""))
	assert.Equal(t, []string{"missing", "restored"}, failureEventKinds(t, s, ctx, interval.ID))
}

// assertDeadlineSnapshot checks the complete persisted outage and its notification admission.
func assertDeadlineSnapshot(t *testing.T, s *Store, ctx context.Context, id string, expected time.Time, lastPing *time.Time, receivers []string) {
	t.Helper()
	var matches bool
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT e.occurred_at = st.missing_since
   AND e.occurred_at = st.last_failure_at
   AND e.occurred_at = st.schedule_deadline
   AND e.reason = st.failure_reason AND e.reason = $2
   AND st.alerting AND st.next_check_at IS NULL
   AND e.schedule_every_ns = s.expected_every_ns
   AND e.schedule_grace_ns = s.grace_period_ns
   AND e.schedule_cron = s.cron AND e.schedule_timezone = s.timezone
   AND e.next_expected_at = $3
   AND e.last_ping_at IS NOT DISTINCT FROM $4::timestamptz
   AND st.last_ping IS NOT DISTINCT FROM $4::timestamptz
   AND e.outage_start IS NULL AND e.failure_message = '' AND e.execution_summary = ''
FROM signal_events e JOIN signals s ON s.id = e.signal_id
JOIN signal_state st ON st.id = s.id
WHERE s.id = $1 AND e.kind = 'missing'
`, id, scheduleBreachReason, expected, lastPing).Scan(&matches))
	assert.True(t, matches)

	var queued, history []string
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT array(SELECT d.receiver_id FROM deliveries d JOIN signal_events e ON e.id = d.event_id
             WHERE e.signal_id = $1 AND e.kind = 'missing'),
       array(SELECT h.receiver_id FROM notification_deliveries h JOIN signal_events e ON e.id = h.event_id
             WHERE e.signal_id = $1 AND e.kind = 'missing' AND h.status = 'pending')
`, id).Scan(&queued, &history))
	assert.ElementsMatch(t, receivers, queued)
	assert.ElementsMatch(t, receivers, history)
}

func TestOrdinaryDeadlineRollback(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Outage rollback"))
	r := createReceiver(t, s, ctx, signal.Receiver{Name: "Ops", Kind: signal.ReceiverWebhook})
	first := createSignal(t, s, ctx, signal.SaveRequest{Title: "First", ExpectedEvery: time.Hour, Receivers: []string{r.ID}})
	second := createSignal(t, s, ctx, signal.SaveRequest{Title: "Second", ExpectedEvery: time.Hour})
	_, err := s.db.Exec(ctx, `UPDATE signal_state SET last_ping = now() - interval '2 hours' WHERE id IN ($1, $2)`, first.ID, second.ID)
	require.NoError(t, err)

	// Reject notification admission after the state and event writes have been attempted.
	_, err = s.db.Exec(ctx, `ALTER TABLE deliveries ADD CONSTRAINT reject_test_delivery CHECK (false) NOT VALID`)
	require.NoError(t, err)
	processed, err := s.MarkMissing(ctx)
	require.Error(t, err)
	assert.Zero(t, processed)
	var alerting, missing, queued, history int
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT (SELECT count(*) FROM signal_state WHERE alerting),
       (SELECT count(*) FROM signal_events WHERE kind = 'missing'),
       (SELECT count(*) FROM deliveries),
       (SELECT count(*) FROM notification_deliveries)
`).Scan(&alerting, &missing, &queued, &history))
	assert.Zero(t, alerting)
	assert.Zero(t, missing)
	assert.Zero(t, queued)
	assert.Zero(t, history)

	_, err = s.db.Exec(ctx, `ALTER TABLE deliveries DROP CONSTRAINT reject_test_delivery`)
	require.NoError(t, err)
	processed, err = s.MarkMissing(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, processed)
	assert.Equal(t, []string{"missing"}, failureEventKinds(t, s, ctx, first.ID))
	assert.Equal(t, []string{"missing"}, failureEventKinds(t, s, ctx, second.ID))
}
