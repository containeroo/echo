package postgres

import (
	"context"
	"crypto/sha256"
	"fmt"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/protocol"
)

// processPingBatch commits independent ordinary successes together and handles complex reports separately.
func (s *Store) processPingBatch(ctx context.Context, requests []ingestion.Ping) ingestion.Result {
	return s.processPingBatchStreaming(ctx, requests, func(int, error) {})
}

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
		assert.Equal(t, 1, result.Fallback)
		assert.Equal(t, ingestion.FallbackCounts{ingestion.FallbackTargetUnavailable: 1}, result.FallbackReasons)
		assertBatchHistory(t, s, ctx, a.ID, 1)
		assertBatchHistory(t, s, ctx, b.ID, 1)
		assertBatchHistory(t, s, ctx, c.ID, 0)
	})
	t.Run("duplicates share writes while active runs use original path", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Batch fallback"))
		a := createSignal(t, s, ctx, signal.Record{Title: "A", ExpectedEvery: time.Hour, PingAlias: "batch-a"})
		b := createSignal(t, s, ctx, signal.Record{Title: "B", ExpectedEvery: time.Hour})
		c := createSignal(t, s, ctx, signal.Record{Title: "C", ExpectedEvery: time.Hour})
		reportRun(t, s, ctx, b.ID, "", "start", "")
		result := s.processPingBatch(ctx, []ingestion.Ping{{Address: a.ID}, {Address: a.PingAlias}, {Address: b.ID}, {Address: c.ID}})
		requireSuccessfulPingBatch(t, result, 4)
		assert.Equal(t, 3, result.Committed)
		assert.Equal(t, 1, result.Fallback)
		assert.Equal(t, ingestion.FallbackCounts{ingestion.FallbackExecution: 1}, result.FallbackReasons)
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
		result := s.processPingBatch(ctx, []ingestion.Ping{{Address: a.ID}, {Address: b.ID}, {Address: a.ID}})
		assert.Zero(t, result.Committed)
		assert.Equal(t, ingestion.FallbackCounts{ingestion.FallbackRollback: 3}, result.FallbackReasons)
		require.Len(t, result.Errors, 3)
		for _, err := range result.Errors {
			require.Error(t, err)
		}
		assertRolledBackPing(t, s, ctx, a.ID)
		assertRolledBackPing(t, s, ctx, b.ID)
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
		requireQueuedPing(t, outcomes)
		requireQueuedPing(t, outcomes)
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
		requireOverlappingPingBatch(t, ctx, results)
		requireOverlappingPingBatch(t, ctx, results)
		assertBatchHistory(t, s, ctx, a.ID, 2)
		assertBatchHistory(t, s, ctx, b.ID, 2)
	})
}

// requireSuccessfulPingBatch verifies that every submitted report has a successful outcome.
func requireSuccessfulPingBatch(t *testing.T, result ingestion.Result, count int) {
	t.Helper()

	require.Len(t, result.Errors, count)
	for _, err := range result.Errors {
		require.NoError(t, err)
	}
}

// assertRolledBackPing verifies that a failed batch leaves no event or signal state change.
func assertRolledBackPing(t *testing.T, s *Store, ctx context.Context, id string) {
	t.Helper()

	assertBatchHistory(t, s, ctx, id, 0)
	state, err := s.Signal(ctx, id)
	require.NoError(t, err)
	assert.Equal(t, signal.Waiting, state.Status)
	assert.Nil(t, state.LastPing)

	var events int
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT count(*)
FROM signal_events
WHERE signal_id = $1
`, id).Scan(&events))
	assert.Zero(t, events)
}

// requireQueuedPing waits for a public Ping call to finish within the test deadline.
func requireQueuedPing(t *testing.T, outcomes <-chan error) {
	t.Helper()

	select {
	case err := <-outcomes:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("queued report did not finish")
	}
}

// requireOverlappingPingBatch checks that both reports in a concurrent batch were handled.
func requireOverlappingPingBatch(t *testing.T, ctx context.Context, results <-chan ingestion.Result) {
	t.Helper()

	select {
	case result := <-results:
		requireSuccessfulPingBatch(t, result, 2)
		assert.Equal(t, 2, result.Committed+result.Fallback)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func TestBatchEligibility(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Bulk eligibility"))
	empty := createSignal(t, s, ctx, signal.Record{Title: "No executions", ExpectedEvery: time.Hour})
	active := createSignal(t, s, ctx, signal.Record{Title: "Explicit active", ExpectedEvery: time.Hour})
	terminal := createSignal(t, s, ctx, signal.Record{Title: "Implicit success", ExpectedEvery: time.Hour})
	expired := createSignal(t, s, ctx, signal.Record{Title: "Implicit expiry", ExpectedEvery: time.Hour, MaxRuntime: time.Minute})
	reportRun(t, s, ctx, active.ID, "", "start", runA)
	reportRun(t, s, ctx, terminal.ID, "", "start", "")
	reportRun(t, s, ctx, terminal.ID, "", "0", "")
	reportRun(t, s, ctx, expired.ID, "", "start", "")
	_, err := s.db.Exec(ctx, `
UPDATE signal_runs
SET started_at = now() - interval '2 minutes', deadline = now() - interval '1 minute'
WHERE signal_id = $1
`, expired.ID)
	require.NoError(t, err)
	require.NoError(t, s.Ping(ctx, expired.ID, ""))
	// Restore health with an explicit completion without replacing the implicit timeout boundary.
	reportRun(t, s, ctx, expired.ID, "", "0", runA)

	requests := []ingestion.Ping{{Address: expired.ID}, {Address: empty.ID}, {Address: active.ID}, {Address: terminal.ID}}
	require.NoError(t, pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "SELECT id FROM signals ORDER BY id FOR UPDATE")
		require.NoError(t, err)
		locked, err := pgx.CollectRows(rows, pgx.RowTo[pgtype.UUID])
		require.NoError(t, err)
		states, err := loadBatchStates(ctx, tx.Conn(), locked)
		if err != nil {
			return err
		}
		batch := pingBatch{requests: requests, result: ingestion.Result{Errors: make([]error, len(requests))}}
		candidates := batch.candidates(states)
		require.Len(t, candidates, len(requests))
		available := []bool{false, true, false, true}
		for i, candidate := range candidates {
			want, err := canRecordStandaloneSuccess(ctx, tx, candidate.state.id.String())
			if err != nil {
				return err
			}
			assert.Equal(t, available[i], candidate.state.standalone)
			assert.Equal(t, want, candidate.state.standalone)
		}
		return nil
	}))

	result := s.processPingBatch(ctx, requests)
	require.Equal(t, 2, result.Committed)
	assert.Equal(t, 2, result.Fallback)
	assert.Equal(t, ingestion.FallbackCounts{ingestion.FallbackExecution: 2}, result.FallbackReasons)
	for _, err := range result.Errors {
		require.NoError(t, err)
	}
	assertBatchHistory(t, s, ctx, empty.ID, 1)
	assertPingHistory(t, s, ctx, active.ID, 1, 1)
	assertPingHistory(t, s, ctx, terminal.ID, 2, 1)
	assertPingHistory(t, s, ctx, expired.ID, 0, 2)
	assert.Equal(t, []string{"missing", "restored"}, failureEventKinds(t, s, ctx, expired.ID))
}

func TestPingBatchConcurrentStart(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx, cancel := context.WithTimeout(scoped(t, "admin", createGroup(t, s, "Concurrent batch start")), 20*time.Second)
	defer cancel()
	m := createSignal(t, s, ctx, signal.Record{Title: "Started", ExpectedEvery: time.Hour})
	other := createSignal(t, s, ctx, signal.Record{Title: "Ordinary", ExpectedEvery: time.Hour})
	tx, err := s.db.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	state, err := loadReportState(ctx, tx, m.ID, false)
	require.NoError(t, err)
	require.NoError(t, startRun(ctx, tx, &state, protocol.RunReport{Action: protocol.RunStart}, time.Now().Truncate(time.Microsecond)))
	var pid int32
	require.NoError(t, tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid))

	results := make(chan ingestion.Result, 1)
	go func() {
		results <- s.processPingBatch(ctx, []ingestion.Ping{{Address: m.ID}, {Address: other.ID}})
	}()
	// The contended target uses the synchronous path and must see the newly committed start.
	require.Eventually(t, func() bool {
		var blocked bool
		err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid)))`, pid).Scan(&blocked)
		return err == nil && blocked
	}, 5*time.Second, 20*time.Millisecond)
	require.NoError(t, tx.Commit(ctx))
	select {
	case result := <-results:
		assert.Equal(t, 1, result.Committed)
		assert.Equal(t, 1, result.Fallback)
		assert.Equal(t, ingestion.FallbackCounts{ingestion.FallbackTargetUnavailable: 1}, result.FallbackReasons)
		for _, err := range result.Errors {
			require.NoError(t, err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	assertPingHistory(t, s, ctx, m.ID, 1, 1)
	assertBatchHistory(t, s, ctx, other.ID, 1)
	history, err := s.ExecutionHistory(ctx, m.ID, "24h")
	require.NoError(t, err)
	require.Len(t, history.Runs, 1)
	assert.NotNil(t, history.Runs[0].StartedAt)
	assert.Equal(t, signal.RunSucceeded, history.Runs[0].Outcome)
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

func TestPingBatchIsolatesRolledBackStatement(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Batch rollback isolation"))
	bad := createSignal(t, s, ctx, signal.Record{Title: "Rejected", ExpectedEvery: time.Hour})
	good := createSignal(t, s, ctx, signal.Record{Title: "Accepted", ExpectedEvery: time.Hour})
	_, err := s.db.Exec(ctx, fmt.Sprintf(`ALTER TABLE signal_events ADD CONSTRAINT reject_one_ping CHECK (kind <> 'ping' OR signal_id <> '%s'::uuid)`, bad.ID))
	require.NoError(t, err)
	result := s.processPingBatch(ctx, []ingestion.Ping{{Address: bad.ID}, {Address: good.ID}})
	require.Error(t, result.Errors[0])
	require.NoError(t, result.Errors[1])
	assert.Equal(t, 2, result.Fallback)
	assert.Equal(t, ingestion.FallbackCounts{ingestion.FallbackRollback: 2}, result.FallbackReasons)
	assertBatchHistory(t, s, ctx, bad.ID, 0)
	assertBatchHistory(t, s, ctx, good.ID, 1)
}

func TestPingBatchAcknowledgesUncontendedSignal(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx, cancel := context.WithTimeout(scoped(t, "admin", createGroup(t, s, "Batch isolation")), 10*time.Second)
	defer cancel()
	locked := createSignal(t, s, ctx, signal.Record{Title: "Locked", ExpectedEvery: time.Hour})
	free := createSignal(t, s, ctx, signal.Record{Title: "Free", ExpectedEvery: time.Hour})
	tx, err := s.db.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	_, err = tx.Exec(ctx, `SELECT id FROM signals WHERE id = $1 FOR UPDATE`, locked.ID)
	require.NoError(t, err)

	config := ingestion.DefaultConfig()
	config.Size, config.Workers, config.Delay = 2, 1, 100*time.Millisecond
	require.NoError(t, s.EnablePingBatching(config, nil))
	t.Cleanup(s.pingQueue.Close)
	lockedResult := make(chan error, 1)
	freeResult := make(chan error, 1)
	go func() { lockedResult <- s.Ping(ctx, locked.ID, "") }()
	go func() { freeResult <- s.Ping(ctx, free.ID, "") }()
	select {
	case err := <-freeResult:
		require.NoError(t, err)
	case <-ctx.Done():
		t.Fatal("uncontended ping waited for the locked signal")
	}
	assertBatchHistory(t, s, ctx, free.ID, 1)
	select {
	case err := <-lockedResult:
		t.Fatalf("locked ping completed before its transaction: %v", err)
	default:
	}
	require.NoError(t, tx.Commit(ctx))
	select {
	case err := <-lockedResult:
		require.NoError(t, err)
	case <-ctx.Done():
		t.Fatal("contended ping did not complete after release")
	}
	assertBatchHistory(t, s, ctx, locked.ID, 1)
}

func TestPingBatchLifecycleFallback(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Batch lifecycle"))
	missing := createSignal(t, s, ctx, signal.Record{Title: "Missing", ExpectedEvery: time.Hour})
	healthy := createSignal(t, s, ctx, signal.Record{Title: "Healthy", ExpectedEvery: time.Hour})
	require.NoError(t, s.Fail(ctx, missing.ID, ""))
	result := s.processPingBatch(ctx, []ingestion.Ping{{Address: missing.ID}, {Address: healthy.ID}})
	for _, err := range result.Errors {
		require.NoError(t, err)
	}
	assert.Equal(t, 1, result.Committed)
	assert.Equal(t, 1, result.Fallback)
	assert.Equal(t, ingestion.FallbackCounts{ingestion.FallbackLifecycle: 1}, result.FallbackReasons)
	assertBatchHistory(t, s, ctx, missing.ID, 0)
	assert.Equal(t, []string{"missing", "restored"}, failureEventKinds(t, s, ctx, missing.ID))
	assertBatchHistory(t, s, ctx, healthy.ID, 1)
}

func TestPingBatchAmbiguousFallback(t *testing.T) {
	t.Parallel()
	batch := pingBatch{
		requests: []ingestion.Ping{{Address: "ambiguous"}, {Address: "other"}},
		result:   ingestion.Result{Errors: make([]error, 2)},
	}
	assert.Empty(t, batch.candidates(map[string]*pingState{"ambiguous": nil}))
	assert.Equal(t, []bool{true, true}, batch.fallback)
	assert.Equal(t, ingestion.FallbackCounts{ingestion.FallbackAmbiguousAddress: 2}, batch.fallbackReasons)
	assert.Zero(t, batch.result.Fallback)
	assert.Zero(t, batch.result.FallbackReasons.Total())
}

func TestPingBatchCommitFailure(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Commit failure"))
	m := createSignal(t, s, ctx, signal.Record{Title: "Deferred failure", ExpectedEvery: time.Hour})
	_, err := s.db.Exec(ctx, `
CREATE FUNCTION reject_ping_commit() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'reject ping at commit';
END;
$$;
CREATE CONSTRAINT TRIGGER reject_ping
AFTER INSERT ON signal_events
DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW WHEN (NEW.kind = 'ping')
EXECUTE FUNCTION reject_ping_commit();
`)
	require.NoError(t, err)

	pings := []ingestion.Ping{{Address: m.ID}}
	result := s.processPingBatchStreaming(ctx, pings, func(int, error) {
		t.Error("published an outcome before commit succeeded")
	})
	require.ErrorContains(t, result.Errors[0], "reject ping at commit")
	assert.Zero(t, result.Committed)
	assert.Zero(t, result.Fallback)
	assertBatchHistory(t, s, ctx, m.ID, 0)
}

func TestRepeatedPingTarget(t *testing.T) {
	t.Parallel()
	a := ingestion.Ping{Address: "first"}
	b := ingestion.Ping{Address: "second"}
	assert.False(t, samePingTarget([]ingestion.Ping{a}))
	assert.False(t, samePingTarget([]ingestion.Ping{a, a, b}))
	assert.True(t, samePingTarget([]ingestion.Ping{a, {Address: a.Address, Token: "different"}}))
}

// BenchmarkPingLockTargets measures lock preparation independently of PostgreSQL latency.
func BenchmarkPingLockTargets(b *testing.B) {
	b.Run("same-uuid", func(b *testing.B) { benchmarkPingLocks(b, 1) })
	b.Run("alternating", func(b *testing.B) { benchmarkPingLocks(b, 2) })
	b.Run("distinct", func(b *testing.B) { benchmarkPingLocks(b, 32) })
	b.Run("same-alias", func(b *testing.B) { benchmarkPingLocks(b, 0) })
}

// benchmarkPingLocks prepares a 32-request batch with the specified number of distinct IDs.
func benchmarkPingLocks(b *testing.B, distinct int) {
	requests := make([]ingestion.Ping, 32)
	for i := range requests {
		if distinct == 0 {
			requests[i].Address = "nightly"
			continue
		}
		digest := sha256.Sum256([]byte{byte(i % distinct)})
		requests[i].Address = uuid.UUID(digest[:16]).String()
	}
	b.ReportAllocs()
	for b.Loop() {
		_, _, err := pingLockTargets(requests)
		if err != nil {
			b.Fatal(err)
		}
	}
}

// TestPingLockTargets checks that only SQL lock inputs are deduplicated.
func TestPingLockTargets(t *testing.T) {
	t.Parallel()
	const id = "abcdef01-2345-6789-abcd-ef0123456789"
	const upper = "ABCDEF01-2345-6789-ABCD-EF0123456789"
	t.Run("mixed addresses and credentials", func(t *testing.T) {
		t.Parallel()
		requests := []ingestion.Ping{
			{Address: id, Token: "first"},
			{Address: "nightly"},
			{Address: id, Token: "second"},
			{Address: upper},
			{Address: "nightly"},
		}
		ids, aliases, err := pingLockTargets(requests)
		require.NoError(t, err)
		require.Len(t, ids, 1)
		assert.Equal(t, id, ids[0].String())
		assert.Equal(t, []string{"nightly", upper}, aliases)
		assert.Equal(t, "second", requests[2].Token)
	})
	t.Run("one repeated alias", func(t *testing.T) {
		t.Parallel()
		ids, aliases, err := pingLockTargets([]ingestion.Ping{{Address: "backup"}, {Address: "backup"}})
		require.NoError(t, err)
		assert.Empty(t, ids)
		assert.Equal(t, []string{"backup"}, aliases)
	})
	t.Run("full batch of distinct targets", func(t *testing.T) {
		t.Parallel()
		requests := make([]ingestion.Ping, ingestion.MaxBatchSize)
		for i := range requests {
			requests[i].Address = fmt.Sprintf("alias-%d", i)
		}
		_, aliases, err := pingLockTargets(requests)
		require.NoError(t, err)
		assert.Len(t, aliases, len(requests))
	})
	t.Run("oversized batch", func(t *testing.T) {
		t.Parallel()
		_, _, err := pingLockTargets(make([]ingestion.Ping, ingestion.MaxBatchSize+1))
		require.Error(t, err)
	})
}
