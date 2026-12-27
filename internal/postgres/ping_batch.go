package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"uuid"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/pkg/protocol"
)

// EnablePingBatching starts the optional ordinary-ping queue before the store is shared with HTTP handlers.
func (s *Store) EnablePingBatching(config ingestion.Config, observer ingestion.Observer) error {
	if err := config.Validate(); err != nil {
		return err
	}

	// Shared limits require each report and its allowance to commit together.
	if config.Size == 0 || s.reportLimits.Signal > 0 || s.reportLimits.Group > 0 {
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
		// Batch workers already bound fallback concurrency.
		result.Errors[i] = s.reportExecution(ctx, ping.Address, ping.Token, protocol.RunReport{Action: protocol.RunSuccess})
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

	states := pingStateIndex{ids: make(map[uuid.UUID]*pingState, len(locked))}
	if err := scanBatchStates(ctx, conn, locked, states.add); err != nil {
		return err
	}

	candidates := b.resolveCandidates(states.lookup)
	writes := acquirePingWrites(len(candidates))
	defer releasePingWrites(writes)
	if err := b.prepareWritesInto(candidates, writes); err != nil {
		return err
	}

	if err := writes.persist(ctx, conn); err != nil {
		return err
	}

	b.committed = writes.events
	return nil
}
