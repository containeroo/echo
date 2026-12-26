package postgres

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPingBatchGroupsAuthenticatedRequests(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Grouped pings"))
	token, err := security.Generate()
	require.NoError(t, err)
	m := createSignal(t, s, ctx, signal.SaveRequest{
		Title:         "Secured cron",
		PingAlias:     "grouped-cron",
		Cron:          "0 8 * * *",
		Timezone:      "Europe/Zurich",
		GracePeriod:   time.Hour,
		Secure:        true,
		PingTokenHash: security.Digest(token),
	})

	// Count actual UPDATE operations rather than inferring them from the transaction ID.
	_, err = s.db.Exec(ctx, `
CREATE TABLE test_ping_updates (signal_id uuid NOT NULL);
CREATE FUNCTION count_test_ping_update() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO test_ping_updates (signal_id) VALUES (NEW.id);
    RETURN NULL;
END;
$$;
CREATE TRIGGER count_test_ping_update
AFTER UPDATE OF last_ping ON signal_state
FOR EACH ROW EXECUTE FUNCTION count_test_ping_update();
`)
	require.NoError(t, err)

	requests := []ingestion.Ping{
		{Address: m.ID, Token: "wrong"},
		{Address: m.PingAlias, Token: token},
		{Address: m.ID, Token: token},
		{Address: m.PingAlias},
		{Address: m.PingAlias, Token: token},
	}
	completed := make(map[int]error)
	result := s.processPingBatchStreaming(ctx, requests, func(index int, err error) {
		_, exists := completed[index]
		assert.False(t, exists, "request completed twice")
		completed[index] = err
		if err == nil {
			// Successful responses must observe the committed history from another connection.
			assertBatchHistory(t, s, ctx, m.ID, 3)
		}
	})
	assert.Equal(t, 3, result.Committed)
	assert.Zero(t, result.Fallback)
	assert.Zero(t, result.FallbackReasons.Total())
	require.Len(t, completed, len(requests))
	for i, err := range result.Errors {
		assert.Equal(t, err, completed[i])
		if i == 0 || i == 3 {
			assert.ErrorIs(t, err, signal.ErrUnauthorized)
			continue
		}
		require.NoError(t, err)
	}

	var updates int
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM test_ping_updates WHERE signal_id = $1`, m.ID).Scan(&updates))
	assert.Equal(t, 1, updates)
	var kinds []string
	var earliest, latest time.Time
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT array_agg(kind ORDER BY id), min(occurred_at), max(occurred_at)
FROM signal_activity
WHERE signal_id = $1
`, m.ID).Scan(&kinds, &earliest, &latest))
	assert.Equal(t, []string{"started", "ping", "ping", "ping"}, kinds)
	assert.True(t, earliest.Equal(latest))
	state, err := s.Signal(ctx, m.ID)
	require.NoError(t, err)
	require.NotNil(t, state.LastPing)
	require.NotNil(t, state.NextExpected)
	assert.True(t, latest.Equal(*state.LastPing))
	next, err := m.NextCron(latest)
	require.NoError(t, err)
	assert.True(t, next.Equal(*state.NextExpected))
}

func TestPingBatchGroupsPreserveLifecycle(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Grouped lifecycle"))
	missing := createSignal(t, s, ctx, signal.SaveRequest{Title: "Missing", ExpectedEvery: time.Hour})
	paused := createSignal(t, s, ctx, signal.SaveRequest{Title: "Paused", ExpectedEvery: time.Hour})
	running := createSignal(t, s, ctx, signal.SaveRequest{Title: "Running", ExpectedEvery: time.Hour})
	ordinary := createSignal(t, s, ctx, signal.SaveRequest{Title: "Ordinary", ExpectedEvery: time.Hour})
	require.NoError(t, s.Fail(ctx, missing.ID, ""))
	require.NoError(t, s.PauseSignal(ctx, paused.ID, signal.PauseRequest{Mode: signal.PauseManual}))
	reportRun(t, s, ctx, running.ID, "", "start", "")

	result := s.processPingBatch(ctx, []ingestion.Ping{
		{Address: missing.ID},
		{Address: running.ID},
		{Address: ordinary.ID},
		{Address: paused.ID},
		{Address: missing.ID},
		{Address: ordinary.ID},
		{Address: running.ID},
		{Address: paused.ID},
	})
	for _, err := range result.Errors {
		require.NoError(t, err)
	}
	assert.Equal(t, 2, result.Committed)
	assert.Equal(t, 6, result.Fallback)
	assert.Equal(t, ingestion.FallbackCounts{
		ingestion.FallbackLifecycle: 4,
		ingestion.FallbackExecution: 2,
	}, result.FallbackReasons)
	assert.Equal(t, []string{"missing", "restored", "ping"}, failureEventKinds(t, s, ctx, missing.ID))
	assertBatchHistory(t, s, ctx, missing.ID, 1)
	assertBatchHistory(t, s, ctx, paused.ID, 2)
	assertPingHistory(t, s, ctx, running.ID, 2, 1)
	assertBatchHistory(t, s, ctx, ordinary.ID, 2)
}

func TestPingBatchGroupsRejectUnauthorized(t *testing.T) {
	t.Parallel()
	state := &pingState{alias: "alias", digest: security.Digest("valid")}
	batch := pingBatch{
		requests: []ingestion.Ping{{Address: "secured"}, {Address: "alias", Token: "invalid"}},
		result:   ingestion.Result{Errors: make([]error, 2)},
	}
	assert.Empty(t, batch.candidates(map[string]*pingState{"secured": state, "alias": state}))
	assert.Zero(t, state.candidate)
	assert.Empty(t, batch.fallback)
	for _, err := range batch.result.Errors {
		assert.ErrorIs(t, err, signal.ErrUnauthorized)
	}
}
