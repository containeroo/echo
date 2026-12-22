package postgres

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPingWrites(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	writes := newPingWrites(3)
	interval := pgtype.UUID{Bytes: [16]byte{1}, Valid: true}
	cron := pgtype.UUID{Bytes: [16]byte{2}, Valid: true}
	require.NoError(t, writes.add(interval, signal.Schedule{ExpectedEvery: time.Hour}, now, 3))
	require.NoError(t, writes.add(cron, signal.Schedule{Cron: "0 8 * * *", Timezone: "Europe/Zurich"}, now.Add(time.Second), 1))
	require.Error(t, writes.add(cron, signal.Schedule{Cron: "invalid", Timezone: "UTC"}, now, 2))
	assert.Equal(t, pgtype.FlatArray[pgtype.UUID]{interval, cron}, writes.ids)
	assert.Equal(t, []int32{3, 1}, writes.counts)
	assert.Equal(t, 4, writes.events)
	assert.Equal(t, []time.Time{now, now.Add(time.Second)}, writes.timestamps)
	require.Len(t, writes.cronDue, 2)
	assert.Nil(t, writes.cronDue[0])
	require.NotNil(t, writes.cronDue[1])
	assert.True(t, time.Date(2026, 12, 13, 7, 0, 0, 0, time.UTC).Equal(*writes.cronDue[1]))
}

func TestBulkPingLifecycle(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Bulk lifecycle"))
	interval := createSignal(t, s, ctx, signal.Record{
		Title:         "Interval",
		ExpectedEvery: time.Hour,
	})
	cron := createSignal(t, s, ctx, signal.Record{
		Title: "Cron",
		Cron:  "0 8 * * *", Timezone: "Europe/Zurich", GracePeriod: time.Hour,
	})
	paused := createSignal(t, s, ctx, signal.Record{Title: "Paused", ExpectedEvery: time.Hour})
	missing := createSignal(t, s, ctx, signal.Record{Title: "Missing", ExpectedEvery: time.Hour})
	require.NoError(t, s.PauseSignal(ctx, paused.ID, signal.PauseRequest{Mode: signal.PauseManual}))
	require.NoError(t, s.Fail(ctx, missing.ID, ""))

	result := s.processPingBatch(ctx, []ingestion.Ping{{Address: cron.ID}, {Address: paused.ID}, {Address: interval.ID}, {Address: missing.ID}})
	assert.Equal(t, 2, result.Committed)
	assert.Equal(t, 2, result.Fallback)
	for _, err := range result.Errors {
		require.NoError(t, err)
	}
	result = s.processPingBatch(ctx, []ingestion.Ping{{Address: interval.ID}, {Address: cron.ID}})
	assert.Equal(t, 2, result.Committed)
	assert.Zero(t, result.Fallback)
	for _, err := range result.Errors {
		require.NoError(t, err)
	}

	for _, m := range []signal.Record{interval, cron} {
		state, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Active, state.Status)
		require.NotNil(t, state.LastPing)
		require.NotNil(t, state.NextExpected)
		next := state.LastPing.Add(time.Hour)
		if m.Cron != "" {
			next, err = m.NextCron(*state.LastPing)
			require.NoError(t, err)
		}
		assert.True(t, next.Equal(*state.NextExpected))
		var kinds []string
		var last time.Time
		require.NoError(t, s.db.QueryRow(ctx, `
SELECT array_agg(kind ORDER BY id), max(occurred_at)
FROM signal_events
WHERE signal_id = $1
`, m.ID).Scan(&kinds, &last))
		assert.Equal(t, []string{"started", "ping", "ping"}, kinds)
		assert.True(t, last.Equal(*state.LastPing))
		assertBatchHistory(t, s, ctx, m.ID, 2)
	}
	state, err := s.Signal(ctx, paused.ID)
	require.NoError(t, err)
	assert.Equal(t, signal.Paused, state.Status)
	assertBatchHistory(t, s, ctx, paused.ID, 1)
	state, err = s.Signal(ctx, missing.ID)
	require.NoError(t, err)
	assert.Equal(t, signal.Active, state.Status)
	assert.Equal(t, []string{"missing", "restored"}, failureEventKinds(t, s, ctx, missing.ID))
	assertBatchHistory(t, s, ctx, missing.ID, 0)
}

func TestBulkPingWriteCountMismatch(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Bulk write count"))
	a := createSignal(t, s, ctx, signal.Record{Title: "A", ExpectedEvery: time.Hour})
	b := createSignal(t, s, ctx, signal.Record{Title: "B", ExpectedEvery: time.Hour})
	// A trigger that suppresses an insert must not turn a partial write into acknowledged success.
	_, err := s.db.Exec(ctx, `
CREATE FUNCTION suppress_test_ping() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.kind = 'ping' THEN
        RETURN NULL;
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER suppress_test_ping
BEFORE INSERT ON signal_events
FOR EACH ROW EXECUTE FUNCTION suppress_test_ping();
`)
	require.NoError(t, err)

	// A direct ping must also roll back its state update when the history insert is suppressed.
	err = s.Ping(ctx, a.ID, "")
	require.ErrorContains(t, err, "batch insert ping events affected 0 rows, expected 1")
	assertRolledBackPing(t, s, ctx, a.ID)

	result := s.processPingBatch(ctx, []ingestion.Ping{{Address: a.ID}, {Address: b.ID}, {Address: a.ID}})
	assert.Zero(t, result.Committed)
	for _, err := range result.Errors {
		require.ErrorContains(t, err, "batch insert ping events affected 0 rows, expected 3")
	}
	for _, id := range []string{a.ID, b.ID} {
		state, err := s.Signal(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, signal.Waiting, state.Status)
		assert.Nil(t, state.LastPing)
		var events int
		require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signal_events WHERE signal_id = $1`, id).Scan(&events))
		assert.Zero(t, events)
	}
}

func TestBatchPingTriggerCalls(t *testing.T) {
	t.Parallel()

	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Trigger calls"))
	m := createSignal(t, s, ctx, signal.Record{Title: "Backup", ExpectedEvery: time.Hour})
	var id pgtype.UUID
	require.NoError(t, id.Scan(m.ID))
	first := time.Now().Add(-time.Minute).Truncate(time.Microsecond)

	// The first ping arms the scheduler and starts history exactly once.
	initial := pingTriggerCalls(t, s, id, first)
	assert.Equal(t, 1, initial["initialize_signal_history"])
	assert.Equal(t, 1, initial["record_monitoring_start"])
	assert.Equal(t, 1, initial["maintain_signal_check"])
	assert.Equal(t, 1, initial["signal_schedule_changed"])

	// The next ping advances the exact deadline without changing the indexed check.
	repeated := pingTriggerCalls(t, s, id, first.Add(time.Second))
	assert.Zero(t, repeated["initialize_signal_history"])
	assert.Zero(t, repeated["record_monitoring_start"])
	assert.Zero(t, repeated["maintain_signal_check"])
	assert.Zero(t, repeated["signal_schedule_changed"])

	check, deadline := readScheduleCheck(t, s, ctx, m.ID)
	require.NotNil(t, check)
	require.NotNil(t, deadline)
	assert.True(t, check.Equal(first.Add(time.Hour)))
	assert.True(t, deadline.Equal(first.Add(time.Hour+time.Second)))

	var starts int
	err := s.db.QueryRow(ctx, `
SELECT count(*)
FROM signal_events
WHERE signal_id = $1 AND kind = 'started'
`, m.ID).Scan(&starts)
	require.NoError(t, err)
	assert.Equal(t, 1, starts)
}

// pingTriggerCalls runs the production batch update and counts actual trigger invocations.
func pingTriggerCalls(t *testing.T, s *Store, id pgtype.UUID, at time.Time) map[string]int {
	t.Helper()

	writes := newPingWrites(1)
	require.NoError(t, writes.add(id, signal.Schedule{ExpectedEvery: time.Hour}, at, 1))

	var plans []struct {
		Triggers []struct {
			Name  string `json:"Trigger Name"`
			Calls int    `json:"Calls"`
		}
	}
	const explain = "EXPLAIN (ANALYZE, FORMAT JSON) " + updateBatchSuccessSQL
	err := s.db.QueryRow(t.Context(), explain, writes.ids, writes.timestamps, writes.cronDue).Scan(&plans)
	require.NoError(t, err)
	require.Len(t, plans, 1)

	calls := make(map[string]int)
	for _, trigger := range plans[0].Triggers {
		calls[trigger.Name] += trigger.Calls
	}
	return calls
}
