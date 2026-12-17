package postgres

import (
	"context"
	"errors"
	"hash/maphash"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/protocol"
)

// EnablePingBatching starts the optional ordinary-ping queue before the store is shared with HTTP handlers.
func (s *Store) EnablePingBatching(config ingestion.Config, observer ingestion.Observer) error {
	if err := config.Validate(); err != nil {
		return err
	}
	if config.Size == 0 {
		return nil
	}
	if s.pingQueue != nil {
		return errors.New("ping batching already enabled")
	}
	queue, err := ingestion.NewStreaming(config, s.processPingBatchStreaming, observer)
	if err != nil {
		return err
	}
	s.pingQueue = queue
	return nil
}

// pingCandidate groups authenticated requests for one locked signal snapshot.
type pingCandidate struct {
	// index identifies the first authenticated request and its result slot.
	index int
	// state contains the locked signal configuration and lifecycle state.
	state *pingState
	// additional holds other authenticated requests for the same signal.
	additional []int
}

// pingBatch holds per-request decisions until the shared transaction commits.
type pingBatch struct {
	// requests contains original addresses and credentials for authentication and fallback.
	requests []ingestion.Ping
	// result records outcomes in request order.
	result ingestion.Result
	// fallback identifies requests requiring the original transactional path.
	fallback []bool
	// fallbackReasons records tentative routing decisions until the shared transaction commits.
	fallbackReasons ingestion.FallbackCounts
	// committed is the tentative count of ordinary pings written in the transaction.
	committed int
}

// processPingBatchStreaming publishes committed fast-path results before potentially slow fallbacks.
func (s *Store) processPingBatchStreaming(ctx context.Context, requests []ingestion.Ping, complete func(int, error)) ingestion.Result {
	batch := pingBatch{
		requests: requests,
		result:   ingestion.Result{Errors: make([]error, len(requests))},
	}
	if err := s.commitPingBatch(ctx, &batch); err != nil {
		return failedPingBatch(batch.result, err)
	}
	return s.finishPingBatch(ctx, &batch, complete)
}

// commitPingBatch releases the pinned connection before any individual fallbacks acquire their own.
func (s *Store) commitPingBatch(ctx context.Context, batch *pingBatch) error {
	pooled, err := s.db.Acquire(ctx)
	if err != nil {
		return err
	}
	defer pooled.Release()

	conn := pooled.Conn()
	if err := batch.persist(ctx, conn); err != nil {
		if !rollbackAllowsRetry(ctx, conn, err) {
			return err
		}
		batch.retryAll()
		return nil
	}

	// Never retry an ambiguous commit or acknowledge an aborted transaction.
	tag, err := conn.Exec(ctx, "COMMIT")
	if err != nil {
		return err
	}
	if tag.String() != "COMMIT" {
		return pgx.ErrTxCommitRollback
	}
	return nil
}

// retryAll replaces tentative routing decisions after a confirmed rollback.
func (b *pingBatch) retryAll() {
	*b = pingBatch{requests: b.requests, result: b.result}
	for i := range b.requests {
		b.deferPing(i, ingestion.FallbackRollback)
	}
}

// rollbackAllowsRetry permits replay only after PostgreSQL confirms rollback of an open transaction.
func rollbackAllowsRetry(ctx context.Context, conn *pgx.Conn, cause error) bool {
	if conn.PgConn().TxStatus() == 'I' {
		return false
	}
	tag, err := conn.Exec(ctx, "ROLLBACK")
	if err != nil || tag.String() != "ROLLBACK" {
		return false
	}
	var databaseError *pgconn.PgError
	return ctx.Err() == nil && errors.As(cause, &databaseError)
}

// finishPingBatch releases settled requests before retrying deferred reports in arrival order.
func (s *Store) finishPingBatch(ctx context.Context, batch *pingBatch, complete func(int, error)) ingestion.Result {
	result := batch.result
	result.Committed = batch.committed
	result.Fallback = batch.fallbackReasons.Total()
	result.FallbackReasons = batch.fallbackReasons

	for i, err := range result.Errors {
		if batch.fallback == nil || !batch.fallback[i] {
			complete(i, err)
		}
	}

	for i, deferred := range batch.fallback {
		if !deferred {
			continue
		}
		ping := batch.requests[i]
		result.Errors[i] = s.ReportExecution(ctx, ping.Address, ping.Token, protocol.RunReport{Action: protocol.RunSuccess})
		complete(i, result.Errors[i])
	}
	return result
}

// failedPingBatch does not acknowledge any request after an uncertain transaction.
func failedPingBatch(result ingestion.Result, err error) ingestion.Result {
	for i := range result.Errors {
		result.Errors[i] = err
	}
	return result
}

// persist resolves and locks the targets before checking execution eligibility and writing ordinary successes in bulk.
func (b *pingBatch) persist(ctx context.Context, conn *pgx.Conn) error {
	locked, err := beginAndLockSignals(ctx, conn, b.requests)
	if err != nil {
		return err
	}
	states, err := loadBatchStates(ctx, conn, locked)
	if err != nil {
		return err
	}
	candidates := b.candidates(states)
	return b.writeSuccesses(ctx, conn, candidates)
}

// loadBatchStates reads only the signals locked by the preceding statement.
func loadBatchStates(ctx context.Context, conn *pgx.Conn, locked pgtype.FlatArray[pgtype.UUID]) (map[string]*pingState, error) {
	if len(locked) == 0 {
		return nil, nil
	}
	// A preceding report may have changed state while the lock statement waited.
	// Only read the canonical IDs actually locked, using a fresh statement snapshot.
	rows, err := conn.Query(ctx, `SELECT `+pingStateColumns+`
FROM signals JOIN signal_state USING (id)
WHERE id = ANY($1::uuid[])
`, locked)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	states := make(map[string]*pingState, len(locked)*2)
	// Allocate snapshots together; addresses referencing the same signal share its snapshot.
	snapshots := make([]pingState, 0, len(locked))
	for rows.Next() {
		snapshots = append(snapshots, pingState{})
		state := &snapshots[len(snapshots)-1]
		if err := scanPingState(rows, state); err != nil {
			return nil, err
		}
		addBatchAddress(states, state.id.String(), state)
		if state.alias != "" {
			addBatchAddress(states, state.alias, state)
		}
	}
	return states, rows.Err()
}

// beginAndLockSignals pipelines BEGIN and ordered locking while skipping contended signals.
func beginAndLockSignals(ctx context.Context, conn *pgx.Conn, requests []ingestion.Ping) (pgtype.FlatArray[pgtype.UUID], error) {
	ids, aliases, err := pingLockTargets(requests)
	if err != nil {
		return nil, err
	}

	var batch pgx.Batch
	batch.Queue("BEGIN")
	const lockSQL = `
SELECT id
FROM signals
WHERE id = ANY($1::uuid[]) OR ping_alias = ANY($2::text[])
ORDER BY id
FOR UPDATE`
	// A single hot signal can wait once for the entire group. Mixed batches
	// must let independent signals proceed without waiting on a busy row.
	query := lockSQL
	if len(requests) < 2 || len(ids)+len(aliases) != 1 {
		query += " SKIP LOCKED"
	}
	batch.Queue(query, ids, aliases)

	results := conn.SendBatch(ctx, &batch)
	if _, err := results.Exec(); err != nil {
		return nil, errors.Join(err, results.Close())
	}
	rows, err := results.Query()
	if err != nil {
		return nil, errors.Join(err, results.Close())
	}
	locked, err := pgx.CollectRows(rows, pgx.RowTo[pgtype.UUID])
	return locked, errors.Join(err, results.Close())
}

// pingTargetSeed randomizes the distribution of public addresses.
var pingTargetSeed = maphash.MakeSeed()

// pingTargetSet stores one-based request positions for a bounded ingestion batch.
type pingTargetSet [2 * ingestion.MaxBatchSize]uint16

// duplicate resolves hash collisions by comparing the original addresses.
func (seen *pingTargetSet) duplicate(requests []ingestion.Ping, index int) bool {
	address := requests[index].Address
	slot := maphash.String(pingTargetSeed, address) % uint64(len(seen))
	for seen[slot] != 0 {
		if requests[seen[slot]-1].Address == address {
			return true
		}
		slot = (slot + 1) % uint64(len(seen))
	}
	seen[slot] = uint16(index + 1)
	return false
}

// pingLockTargets separates canonical IDs from aliases for the ordered lock query.
func pingLockTargets(requests []ingestion.Ping) (pgtype.FlatArray[pgtype.UUID], []string, error) {
	// Keep the probing table at most half full, even for direct callers.
	if len(requests) > ingestion.MaxBatchSize {
		return nil, nil, errors.New("ping batch exceeds maximum size")
	}

	// Collapse only lock inputs. Authentication and event counts use the original requests.
	if samePingTarget(requests) {
		requests = requests[:1]
	}

	var seen pingTargetSet
	ids := make(pgtype.FlatArray[pgtype.UUID], 0, len(requests))
	var aliases []string
	for i, ping := range requests {
		if seen.duplicate(requests, i) {
			continue
		}

		// Only canonical lowercase IDs may bypass alias resolution.
		id, ok := signal.ParseCanonicalID(ping.Address)
		if !ok {
			aliases = append(aliases, ping.Address)
			continue
		}

		ids = append(ids, pgtype.UUID{Bytes: id, Valid: true})
	}
	return ids, aliases, nil
}

// samePingTarget identifies repeated requests that can share a single lock wait.
func samePingTarget(requests []ingestion.Ping) bool {
	if len(requests) < 2 {
		return false
	}
	for _, request := range requests[1:] {
		if request.Address != requests[0].Address {
			return false
		}
	}
	return true
}

// addBatchAddress marks ambiguous addresses so they can use the original resolver.
func addBatchAddress(states map[string]*pingState, address string, state *pingState) {
	if previous, exists := states[address]; exists && previous != state {
		states[address] = nil
		return
	}
	states[address] = state
}

// deferPing records one tentative synchronous routing decision for an original request.
func (b *pingBatch) deferPing(index int, reason ingestion.FallbackReason) {
	if b.fallback == nil {
		b.fallback = make([]bool, len(b.requests))
	}
	b.fallback[index] = true
	b.fallbackReasons[reason]++
}

// deferCandidate routes every authenticated request in a group through the individual path.
func (b *pingBatch) deferCandidate(candidate pingCandidate, reason ingestion.FallbackReason) {
	b.deferPing(candidate.index, reason)
	for _, index := range candidate.additional {
		b.deferPing(index, reason)
	}
}

// candidates authenticates each request and groups eligible addresses by locked signal.
func (b *pingBatch) candidates(states map[string]*pingState) []pingCandidate {
	if hasAmbiguousBatchAddress(states, b.requests) {
		// An inconsistent address mapping must not bypass authentication. Use the individual path.
		for i := range b.requests {
			b.deferPing(i, ingestion.FallbackAmbiguousAddress)
		}
		return nil
	}

	candidates := make([]pingCandidate, 0, len(b.requests))
	for i, ping := range b.requests {
		state := states[ping.Address]
		if state == nil {
			// A missing snapshot may be a locked signal; the ordinary path resolves it safely.
			b.deferPing(i, ingestion.FallbackTargetUnavailable)
			continue
		}
		if !security.Matches(state.digest, ping.Token) {
			b.result.Errors[i] = signal.ErrUnauthorized
			continue
		}

		// UUID and alias lookups share the same snapshot. Store its one-based group index
		// so the common single-report case needs no separate map or index slice.
		if state.candidate != 0 {
			candidate := &candidates[state.candidate-1]
			candidate.additional = append(candidate.additional, i)
			continue
		}
		candidates = append(candidates, pingCandidate{index: i, state: state})
		state.candidate = len(candidates)
	}
	return candidates
}

// hasAmbiguousBatchAddress detects conflicting address mappings before routing any requests.
func hasAmbiguousBatchAddress(states map[string]*pingState, requests []ingestion.Ping) bool {
	for _, ping := range requests {
		if state, exists := states[ping.Address]; exists && state == nil {
			return true
		}
	}
	return false
}

// writeSuccesses collects ordinary successes and defers lifecycle transitions to the synchronous path.
func (b *pingBatch) writeSuccesses(ctx context.Context, conn *pgx.Conn, candidates []pingCandidate) error {
	writes := newPingWrites(len(candidates))
	for _, candidate := range candidates {
		// All ordinary reports for this signal share a logical processing time.
		now := time.Now().Truncate(time.Microsecond)
		if !candidate.state.standalone {
			b.deferCandidate(candidate, ingestion.FallbackExecution)
			continue
		}
		if !ordinarySuccessEligible(candidate.state.alerting, candidate.state.pauseMode, candidate.state.schedule, candidate.state.due, now) {
			b.deferCandidate(candidate, ingestion.FallbackLifecycle)
			continue
		}
		if err := writes.add(candidate.state.id, candidate.state.schedule, now, 1+len(candidate.additional)); err != nil {
			return err
		}
	}
	if err := writes.persist(ctx, conn); err != nil {
		return err
	}
	b.committed = writes.events
	return nil
}
