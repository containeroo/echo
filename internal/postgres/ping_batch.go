package postgres

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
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
	queue, err := ingestion.New(config, s.processPingBatch, observer)
	if err != nil {
		return err
	}
	s.pingQueue = queue
	return nil
}

// pingCandidate associates a request with a locked signal snapshot.
type pingCandidate struct {
	// index identifies the original request and its result slot.
	index int
	// state contains the locked signal configuration and lifecycle state.
	state *reportState
}

// pingBatch holds per-request decisions until the shared transaction commits.
type pingBatch struct {
	// requests contains original addresses and credentials for authentication and fallback.
	requests []ingestion.Ping
	// result records outcomes in request order.
	result ingestion.Result
	// fallback identifies requests requiring the original transactional path.
	fallback []int
	// committed is the tentative count of ordinary pings written in the transaction.
	committed int
}

// processPingBatch commits independent ordinary successes together and handles complex reports separately.
func (s *Store) processPingBatch(ctx context.Context, requests []ingestion.Ping) ingestion.Result {
	batch := pingBatch{
		requests: requests,
		result:   ingestion.Result{Errors: make([]error, len(requests))},
	}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error { return batch.persist(ctx, tx) })
	if err != nil {
		// A commit error can be ambiguous. Never retry the batch automatically.
		for i := range batch.result.Errors {
			batch.result.Errors[i] = err
		}
		return batch.result
	}
	batch.result.Committed = batch.committed
	batch.result.Fallback = len(batch.fallback)
	slices.Sort(batch.fallback)
	for _, i := range batch.fallback {
		ping := requests[i]
		batch.result.Errors[i] = s.ReportExecution(ctx, ping.Address, ping.Token, signal.RunReport{Action: signal.RunSuccess})
	}
	return batch.result
}

// persist resolves and locks the targets before pipelining eligibility checks and ordinary success writes.
func (b *pingBatch) persist(ctx context.Context, tx pgx.Tx) error {
	states, err := loadBatchStates(ctx, tx, b.requests)
	if err != nil {
		return err
	}
	candidates := b.candidates(states)
	if len(candidates) == 0 {
		return nil
	}
	available, err := batchEligibility(ctx, tx, candidates)
	if err != nil {
		return err
	}
	return b.writeSuccesses(ctx, tx, candidates, available)
}

// loadBatchStates locks all matching signal rows in canonical ID order across replicas.
func loadBatchStates(ctx context.Context, tx pgx.Tx, requests []ingestion.Ping) (map[string]*reportState, error) {
	addresses := make([]string, len(requests))
	for i, ping := range requests {
		addresses[i] = ping.Address
	}
	rows, err := tx.Query(ctx, `SELECT `+reportStateColumns+`
FROM signals
WHERE id = ANY($1::text[]) OR ping_alias = ANY($1::text[])
ORDER BY id
FOR UPDATE
`, addresses)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	states := make(map[string]*reportState, len(requests)*2)
	for rows.Next() {
		state, err := scanReportState(rows)
		if err != nil {
			return nil, err
		}
		addBatchAddress(states, state.id, &state)
		if state.alias != "" {
			addBatchAddress(states, state.alias, &state)
		}
	}
	return states, rows.Err()
}

// addBatchAddress marks ambiguous addresses so they can use the original resolver.
func addBatchAddress(states map[string]*reportState, address string, state *reportState) {
	if previous, exists := states[address]; exists && previous != state {
		states[address] = nil
		return
	}
	states[address] = state
}

// candidates authenticates under the row lock and defers duplicate targets and ambiguous addresses.
func (b *pingBatch) candidates(states map[string]*reportState) []pingCandidate {
	counts, ambiguous := batchTargetCounts(states, b.requests)
	if ambiguous {
		// An ambiguous legacy ID may overlap another request. Use the original path for the whole batch.
		for i := range b.requests {
			b.fallback = append(b.fallback, i)
		}
		return nil
	}
	candidates := make([]pingCandidate, 0, len(b.requests))
	for i, ping := range b.requests {
		state := states[ping.Address]
		if state == nil {
			b.result.Errors[i] = signal.ErrUnknown
			continue
		}
		if !security.Matches(state.digest, ping.Token) {
			b.result.Errors[i] = signal.ErrUnauthorized
			continue
		}
		if counts[state.id] > 1 {
			b.fallback = append(b.fallback, i)
			continue
		}
		candidates = append(candidates, pingCandidate{index: i, state: state})
	}
	return candidates
}

// batchTargetCounts identifies duplicate canonical targets and ambiguous legacy addresses.
func batchTargetCounts(states map[string]*reportState, requests []ingestion.Ping) (map[string]int, bool) {
	counts := make(map[string]int, len(requests))
	for _, ping := range requests {
		state, exists := states[ping.Address]
		if exists && state == nil {
			return nil, true
		}
		if state != nil {
			counts[state.id]++
		}
	}
	return counts, false
}

// batchEligibility reads execution correlation after all signal locks are acquired.
func batchEligibility(ctx context.Context, tx pgx.Tx, candidates []pingCandidate) ([]bool, error) {
	var batch pgx.Batch
	for _, candidate := range candidates {
		batch.Queue(standaloneEligibilitySQL, candidate.state.id)
	}
	results := tx.SendBatch(ctx, &batch)
	available := make([]bool, len(candidates))
	for i := range candidates {
		if err := results.QueryRow().Scan(&available[i]); err != nil {
			return nil, errors.Join(err, results.Close())
		}
	}
	return available, results.Close()
}

// writeSuccesses reuses lifecycle SQL in one pipeline and defers all state transitions to the synchronous path.
func (b *pingBatch) writeSuccesses(ctx context.Context, tx pgx.Tx, candidates []pingCandidate, available []bool) error {
	var writes pgx.Batch
	report := signal.RunReport{Action: signal.RunSuccess}
	for i, candidate := range candidates {
		now := time.Now().Truncate(time.Microsecond)
		if !available[i] || !standaloneSuccessEligible(candidate.state, report, now) {
			b.fallback = append(b.fallback, candidate.index)
			continue
		}
		if err := queueStandaloneSuccess(&writes, candidate.state, report, now); err != nil {
			return err
		}
		b.committed++
	}
	if writes.Len() == 0 {
		return nil
	}
	return tx.SendBatch(ctx, &writes).Close()
}
