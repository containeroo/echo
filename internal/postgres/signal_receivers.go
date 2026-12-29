package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
)

// replaceReceiverAssignments reconciles assigned destinations while the signal row is locked.
func replaceReceiverAssignments(ctx context.Context, tx pgx.Tx, id string, m signal.SaveRequest) error {
	if _, err := tx.Exec(ctx, `
DELETE FROM signal_receivers
WHERE signal_id = $1
  AND NOT (receiver_id = ANY(coalesce($2::text[], '{}'::text[])))
`, id, m.Receivers); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, `
INSERT INTO signal_receivers (signal_id, receiver_id, enabled)
SELECT $1::text::uuid, requested.id, NOT (requested.id = ANY(coalesce($3::text[], '{}'::text[])))
FROM (SELECT DISTINCT unnest($2::text[]) AS id) requested
ON CONFLICT (signal_id, receiver_id) DO UPDATE SET enabled = EXCLUDED.enabled
WHERE signal_receivers.enabled IS DISTINCT FROM EXCLUDED.enabled
`, id, m.Receivers, m.DisabledReceivers); err != nil {
		return err
	}

	return cancelInactiveDeliveries(ctx, tx, id)
}

// SetSignalReceiverEnabled serializes a scoped assignment update with ping and transfer transactions.
func (s *Store) SetSignalReceiverEnabled(ctx context.Context, id, receiver string, enabled bool) error {
	scope := group.FromContext(ctx)
	return s.organizationWrite(ctx, scope.Actor, func(tx pgx.Tx) error {
		if err := requireGroup(ctx, tx, scope.Actor, scope.GroupID, group.Member); err != nil {
			return err
		}
		if err := lockSignal(ctx, tx, scope.GroupID, id); err != nil {
			return err
		}

		tag, err := tx.Exec(ctx, `
UPDATE signal_receivers
SET enabled = $3
WHERE signal_id = $1 AND receiver_id = $2
`, id, receiver, enabled)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return signal.ErrUnknown
		}
		if enabled {
			return nil
		}

		return cancelInactiveDeliveries(ctx, tx, id)
	})
}

// cancelInactiveDeliveries removes queued work for muted or detached destinations, preserving its history.
func cancelInactiveDeliveries(ctx context.Context, tx pgx.Tx, id string) error {
	// Removing the queue row also invalidates any outstanding delivery claim.
	_, err := tx.Exec(ctx, `
DELETE FROM deliveries d
USING signal_events e
WHERE d.event_id = e.id AND e.signal_id = $1
  AND NOT EXISTS (
      SELECT 1 FROM signal_receivers sr
      WHERE sr.signal_id = e.signal_id AND sr.receiver_id = d.receiver_id AND sr.enabled
  )
`, id)
	return err
}

// AssignSignalReceiver adds a scoped assignment without overwriting concurrent edits or existing mutes.
func (s *Store) AssignSignalReceiver(ctx context.Context, id, receiver string) error {
	scope := group.FromContext(ctx)
	return s.organizationWrite(ctx, scope.Actor, func(tx pgx.Tx) error {
		if err := requireGroup(ctx, tx, scope.Actor, scope.GroupID, group.Member); err != nil {
			return err
		}

		if err := lockSignal(ctx, tx, scope.GroupID, id); err != nil {
			return err
		}

		if err := unmanagedSignal(ctx, tx, scope.GroupID, id); err != nil {
			return err
		}

		if err := validateReceiverScope(ctx, tx, scope.GroupID, []string{receiver}); err != nil {
			return err
		}

		_, err := tx.Exec(ctx, `
INSERT INTO signal_receivers (signal_id, receiver_id, enabled)
VALUES ($1::text::uuid, $2, true)
ON CONFLICT (signal_id, receiver_id) DO NOTHING
`, id, receiver)
		return err
	})
}
