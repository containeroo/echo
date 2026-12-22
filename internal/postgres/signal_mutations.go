package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
)

// MoveSignal preserves ping identifiers and history while atomically replacing group-specific assignments.
func (s *Store) MoveSignal(ctx context.Context, actor, source, destination, id string, receivers []string) error {
	if !validSignalTransfer(source, destination) {
		return group.ErrInvalid
	}
	return s.organizationWrite(ctx, actor, func(tx pgx.Tx) error {
		if err := prepareSignalTransfer(ctx, tx, actor, source, destination, id, receivers); err != nil {
			return err
		}
		if err := checkGroupQuota(ctx, tx, destination, s.quotas.Signals, signalQuotaSQL); err != nil {
			return err
		}
		if err := removeGroupReceiverAssignments(ctx, tx, id, destination); err != nil {
			return err
		}
		if err := moveSignalToGroup(ctx, tx, id, destination); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
INSERT INTO signal_receivers (signal_id, receiver_id)
SELECT $1::text::uuid, unnest($2::text[])
ON CONFLICT DO NOTHING
`, id, receivers)
		return err
	})
}

// prepareSignalTransfer checks both group roles, locks the signal and validates destination receivers.
func prepareSignalTransfer(ctx context.Context, tx pgx.Tx, actor, source, destination, id string, receivers []string) error {
	if err := requireGroup(ctx, tx, actor, source, group.Manager); err != nil {
		return err
	}
	if err := requireGroup(ctx, tx, actor, destination, group.Manager); err != nil {
		return err
	}
	if err := lockSignal(ctx, tx, source, id); err != nil {
		return err
	}
	if err := unmanagedSignal(ctx, tx, source, id); err != nil {
		return err
	}
	return validateReceiverScope(ctx, tx, destination, receivers)
}

// removeGroupReceiverAssignments cancels old group deliveries and detaches group-owned receivers.
func removeGroupReceiverAssignments(ctx context.Context, tx pgx.Tx, id, destination string) error {
	// Invalidate outstanding claims before dropping old group destinations.
	if _, err := tx.Exec(ctx, `
DELETE FROM deliveries d
USING signal_events e, receivers r
WHERE d.event_id = e.id AND d.receiver_id = r.id AND e.signal_id = $1
  AND r.group_id IS NOT NULL AND r.group_id <> $2
`, id, destination); err != nil {
		return err
	}

	_, err := tx.Exec(ctx, `
DELETE FROM signal_receivers sr
USING receivers r
WHERE sr.receiver_id = r.id AND sr.signal_id = $1 AND r.group_id IS NOT NULL
`, id)
	return err
}

// moveSignalToGroup retains the browser slug when available and updates the owning group.
func moveSignalToGroup(ctx context.Context, tx pgx.Tx, id, destination string) error {
	var previousSlug string
	if err := tx.QueryRow(ctx, "SELECT slug FROM signals WHERE id = $1", id).Scan(&previousSlug); err != nil {
		return err
	}
	slug, err := availableResourceSlug(ctx, tx, signalSlugQuery, destination, previousSlug, true)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
UPDATE signals
SET group_id = $2, slug = $3
WHERE id = $1
`, id, destination, slug)
	return err
}

// lockSignal ensures a mutation addresses a signal in the selected group and serializes with pings.
func lockSignal(ctx context.Context, tx pgx.Tx, groupID, id string) error {
	var found string
	err := tx.QueryRow(ctx, `
SELECT id
FROM signals
WHERE id = $1::text::uuid AND group_id = $2
FOR UPDATE
`, signalIDParameter(id), groupID).Scan(&found)
	if errors.Is(err, pgx.ErrNoRows) {
		return signal.ErrUnknown
	}

	return err
}

// DeleteSignal removes one signal and its history within an authorized group.
func (s *Store) DeleteSignal(ctx context.Context, id string) error {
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
		_, err := tx.Exec(ctx, `
DELETE FROM signals
WHERE id = $1 AND group_id = $2
`, id, scope.GroupID)

		return err
	})
}

// DeleteReceiver removes a receiver only from its actual owning scope.
func (s *Store) DeleteReceiver(ctx context.Context, id string) error {
	scope := group.FromContext(ctx)
	return s.organizationWrite(ctx, scope.Actor, func(tx pgx.Tx) error {
		if err := authorizeReceiverWrite(ctx, tx, scope); err != nil {
			return err
		}
		if err := unmanagedReceiver(ctx, tx, scope.GroupID, id); err != nil {
			return err
		}
		result, err := tx.Exec(ctx, `
DELETE FROM receivers
WHERE id = $1 AND group_id IS NOT DISTINCT FROM nullif($2, '')
`, id, scope.GroupID)
		if err != nil {
			return err
		}
		if result.RowsAffected() == 0 {
			return signal.ErrUnknown
		}
		return nil
	})
}

// authorizeReceiverWrite distinguishes instance-owned receivers from group-owned receivers.
func authorizeReceiverWrite(ctx context.Context, db organizationQuery, scope group.Scope) error {
	if scope.Global && scope.GroupID == "" {
		return requireAdministrator(ctx, db, scope.Actor)
	}
	if scope.Global || scope.GroupID == "" {
		return group.ErrForbidden
	}
	return requireGroup(ctx, db, scope.Actor, scope.GroupID, group.Member)
}

// validSignalTransfer requires distinct, nonempty source and destination group IDs.
func validSignalTransfer(source, destination string) bool {
	return source != destination &&
		source != "" && destination != ""
}
