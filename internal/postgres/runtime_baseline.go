package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
)

// ResetRuntimeBaseline starts a new learning period without altering execution history or health.
func (s *Store) ResetRuntimeBaseline(ctx context.Context, id string) error {
	scope := group.FromContext(ctx)
	if !isBrowserGroupHistoryScope(ctx, scope) {
		return group.ErrForbidden
	}
	return s.organizationWrite(ctx, scope.Actor, func(tx pgx.Tx) error {
		if err := requireGroup(ctx, tx, scope.Actor, scope.GroupID, group.Member); err != nil {
			return err
		}
		if err := lockSignal(ctx, tx, scope.GroupID, id); err != nil {
			return err
		}
		return resetRuntimeBaseline(ctx, tx, id)
	})
}

// resetRuntimeBaseline records the learning cutoff and audit event under the locked signal.
func resetRuntimeBaseline(ctx context.Context, tx pgx.Tx, id string) error {
	// Use run identities rather than clocks so concurrent replicas agree on sample membership.
	tag, err := tx.Exec(ctx, `
UPDATE signals SET runtime_baseline_reset_after = greatest(
    runtime_baseline_reset_after,
    coalesce((SELECT max(id) FROM signal_runs WHERE signal_id = $1), 0)
)
WHERE id = $1 AND degradation_percent > 0
`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return signal.ErrInvalid
	}
	if err := persistDegradation(ctx, tx, id, signal.DegradationState{}); err != nil {
		return err
	}
	return recordEvent(ctx, tx, signal.Event{
		SignalID: id,
		Kind:     signal.EventRuntimeBaselineReset,
		At:       time.Now().Truncate(time.Microsecond),
		Reason:   "Runtime baseline reset; learning from new executions",
	})
}
