package postgres

import (
	"context"
	"errors"
	"time"
	"uuid"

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
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return failedPingBatch(batch.result, err)
	}
	if err := batch.persist(ctx, tx); err != nil {
		if !rollbackAllowsRetry(ctx, tx, err) {
			return failedPingBatch(batch.result, err)
		}
		// Discard every tentative decision, including authentication errors.
		batch = pingBatch{requests: requests, result: batch.result}
		for i := range requests {
			batch.deferPing(i, ingestion.FallbackRollback)
		}
		return s.finishPingBatch(ctx, &batch, complete)
	}

	// An ambiguous commit must never be retried.
	if err := tx.Commit(ctx); err != nil {
		return failedPingBatch(batch.result, err)
	}
	return s.finishPingBatch(ctx, &batch, complete)
}

// rollbackAllowsRetry always rolls back and permits replay only after a confirmed PostgreSQL statement failure.
func rollbackAllowsRetry(ctx context.Context, tx pgx.Tx, cause error) bool {
	if err := tx.Rollback(ctx); err != nil {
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
func (b *pingBatch) persist(ctx context.Context, tx pgx.Tx) error {
	states, err := loadBatchStates(ctx, tx, b.requests)
	if err != nil {
		return err
	}
	candidates := b.candidates(states)
	return b.writeSuccesses(ctx, tx, candidates)
}

// loadBatchStates locks all matching signal rows in canonical ID order across replicas.
func loadBatchStates(ctx context.Context, tx pgx.Tx, requests []ingestion.Ping) (map[string]*pingState, error) {
	locked, err := lockBatchSignals(ctx, tx, requests)
	if err != nil {
		return nil, err
	}
	if len(locked) == 0 {
		return nil, nil
	}
	// A preceding report may have changed state while the lock statement waited.
	// Only read the canonical IDs actually locked, using a fresh statement snapshot.
	rows, err := tx.Query(ctx, `SELECT `+pingStateColumns+`
FROM signals JOIN signal_state USING (id)
WHERE id = ANY($1::uuid[])
`, locked)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	states := make(map[string]*pingState, len(requests)*2)
	// Allocate snapshots together; addresses referencing the same signal share its snapshot.
	snapshots := make([]pingState, 0, len(requests))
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

// lockBatchSignals skips contended signals so they cannot stall unrelated batch requests.
func lockBatchSignals(ctx context.Context, tx pgx.Tx, requests []ingestion.Ping) (pgtype.FlatArray[pgtype.UUID], error) {
	ids := make(pgtype.FlatArray[pgtype.UUID], 0, len(requests))
	var aliases []string
	for _, ping := range requests {
		// Only canonical lowercase IDs may bypass alias resolution.
		if !signal.IsCanonicalID(ping.Address) {
			aliases = append(aliases, ping.Address)
			continue
		}
		id, err := uuid.Parse(ping.Address)
		if err != nil {
			return nil, err
		}
		ids = append(ids, pgtype.UUID{Bytes: id, Valid: true})
	}
	rows, err := tx.Query(ctx, `
SELECT id
FROM signals
WHERE id = ANY($1::uuid[]) OR ping_alias = ANY($2::text[])
ORDER BY id
FOR UPDATE SKIP LOCKED
`, ids, aliases)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[pgtype.UUID])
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
func (b *pingBatch) writeSuccesses(ctx context.Context, tx pgx.Tx, candidates []pingCandidate) error {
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
	if err := writes.persist(ctx, tx); err != nil {
		return err
	}
	b.committed = writes.events
	return nil
}
