package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPingBatch(t *testing.T) {
	t.Parallel()
	t.Run("valid and invalid reports remain independent", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Batch authentication"))
		token, err := security.Generate()
		require.NoError(t, err)
		a := createSignal(t, s, ctx, signal.Record{Title: "A", ExpectedEvery: time.Hour, PingAlias: "batch-a", Secure: true, PingTokenHash: security.Digest(token)})
		b := createSignal(t, s, ctx, signal.Record{Title: "B", ExpectedEvery: time.Hour})
		c := createSignal(t, s, ctx, signal.Record{Title: "C", ExpectedEvery: time.Hour, Secure: true, PingTokenHash: security.Digest(token + "other")})
		result := s.processPingBatch(ctx, []ingestion.Ping{{Address: a.PingAlias, Token: token}, {Address: b.ID}, {Address: c.ID, Token: token}, {Address: "does-not-exist"}})
		require.Len(t, result.Errors, 4)
		require.NoError(t, result.Errors[0])
		require.NoError(t, result.Errors[1])
		assert.ErrorIs(t, result.Errors[2], signal.ErrUnauthorized)
		assert.ErrorIs(t, result.Errors[3], signal.ErrUnknown)
		assert.Equal(t, 2, result.Committed)
		assert.Zero(t, result.Fallback)
		assertBatchHistory(t, s, ctx, a.ID, 1)
		assertBatchHistory(t, s, ctx, b.ID, 1)
		assertBatchHistory(t, s, ctx, c.ID, 0)
	})
	t.Run("duplicates and active runs use original path", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Batch fallback"))
		a := createSignal(t, s, ctx, signal.Record{Title: "A", ExpectedEvery: time.Hour, PingAlias: "batch-a"})
		b := createSignal(t, s, ctx, signal.Record{Title: "B", ExpectedEvery: time.Hour})
		c := createSignal(t, s, ctx, signal.Record{Title: "C", ExpectedEvery: time.Hour})
		reportRun(t, s, ctx, b.ID, "", "start", "")
		result := s.processPingBatch(ctx, []ingestion.Ping{{Address: a.ID}, {Address: a.PingAlias}, {Address: b.ID}, {Address: c.ID}})
		for _, err := range result.Errors {
			require.NoError(t, err)
		}
		assert.Equal(t, 1, result.Committed)
		assert.Equal(t, 3, result.Fallback)
		assertBatchHistory(t, s, ctx, a.ID, 2)
		assertPingHistory(t, s, ctx, b.ID, 1, 1)
		assertBatchHistory(t, s, ctx, c.ID, 1)
		history, err := s.ExecutionHistory(ctx, b.ID, "24h")
		require.NoError(t, err)
		require.Len(t, history.Runs, 1)
		assert.NotNil(t, history.Runs[0].StartedAt)
	})
	t.Run("failed statement rolls back every fast path write", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Batch rollback"))
		a := createSignal(t, s, ctx, signal.Record{Title: "A", ExpectedEvery: time.Hour})
		b := createSignal(t, s, ctx, signal.Record{Title: "B", ExpectedEvery: time.Hour})
		_, err := s.db.Exec(ctx, `ALTER TABLE signal_events ADD CONSTRAINT reject_batch_ping CHECK (kind <> 'ping')`)
		require.NoError(t, err)
		result := s.processPingBatch(ctx, []ingestion.Ping{{Address: a.ID}, {Address: b.ID}})
		assert.Zero(t, result.Committed)
		for _, err := range result.Errors {
			require.Error(t, err)
		}
		assertBatchHistory(t, s, ctx, a.ID, 0)
		assertBatchHistory(t, s, ctx, b.ID, 0)
	})
	t.Run("enabled queue preserves the public Ping contract", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Queued pings"))
		a := createSignal(t, s, ctx, signal.Record{Title: "A", ExpectedEvery: time.Hour})
		b := createSignal(t, s, ctx, signal.Record{Title: "B", ExpectedEvery: time.Hour})
		config := ingestion.DefaultConfig()
		config.Size = 2
		config.Workers = 1
		config.Delay = 10 * time.Millisecond
		require.NoError(t, s.EnablePingBatching(config, nil))
		t.Cleanup(s.pingQueue.Close)
		outcomes := make(chan error, 2)
		go func() { outcomes <- s.Ping(ctx, a.ID, "") }()
		go func() { outcomes <- s.Ping(ctx, b.ID, "") }()
		for range 2 {
			select {
			case err := <-outcomes:
				require.NoError(t, err)
			case <-time.After(10 * time.Second):
				t.Fatal("queued report did not finish")
			}
		}
		assertBatchHistory(t, s, ctx, a.ID, 1)
		assertBatchHistory(t, s, ctx, b.ID, 1)
	})
	t.Run("overlapping batches lock in canonical order", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx, cancel := context.WithTimeout(scoped(t, "admin", createGroup(t, s, "Batch locks")), 10*time.Second)
		defer cancel()
		a := createSignal(t, s, ctx, signal.Record{Title: "A", ExpectedEvery: time.Hour})
		b := createSignal(t, s, ctx, signal.Record{Title: "B", ExpectedEvery: time.Hour})
		results := make(chan ingestion.Result, 2)
		go func() { results <- s.processPingBatch(ctx, []ingestion.Ping{{Address: a.ID}, {Address: b.ID}}) }()
		go func() { results <- s.processPingBatch(ctx, []ingestion.Ping{{Address: b.ID}, {Address: a.ID}}) }()
		for range 2 {
			select {
			case result := <-results:
				for _, err := range result.Errors {
					require.NoError(t, err)
				}
				assert.Equal(t, 2, result.Committed)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
		assertBatchHistory(t, s, ctx, a.ID, 2)
		assertBatchHistory(t, s, ctx, b.ID, 2)
	})
}

// assertBatchHistory verifies ordinary pings do not create execution rows.
func assertBatchHistory(t *testing.T, s *Store, ctx context.Context, id string, want int) {
	t.Helper()
	assertPingHistory(t, s, ctx, id, want, 0)
}

// assertPingHistory checks activity and execution counts independently.
func assertPingHistory(t *testing.T, s *Store, ctx context.Context, id string, want, wantRuns int) {
	t.Helper()
	var runs, events int
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signal_runs WHERE signal_id=$1`, id).Scan(&runs))
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signal_events WHERE signal_id=$1 AND kind='ping'`, id).Scan(&events))
	assert.Equal(t, wantRuns, runs)
	assert.Equal(t, want, events)
}
