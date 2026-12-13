package postgres

import (
	"context"
	"errors"

	"github.com/containeroo/echo/internal/group"
	"github.com/jackc/pgx/v5"
)

// requireUnmanaged rejects edits to file-managed resources inside the organization transaction.
// Callers authorize the scope first; the fixed query includes that scope where applicable.
func requireUnmanaged(ctx context.Context, tx pgx.Tx, query string, args ...any) error {
	var managed bool
	err := tx.QueryRow(ctx, query, args...).Scan(&managed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // Preserve the caller's existing not-found behavior.
	}
	if err != nil {
		return err
	}

	if managed {
		return group.ErrManaged
	}

	return nil
}

// unmanagedSignal protects signal configuration but deliberately not its operational controls.
func unmanagedSignal(ctx context.Context, tx pgx.Tx, groupID, id string) error {
	return requireUnmanaged(ctx, tx, `
SELECT config_key IS NOT NULL
FROM signals
WHERE group_id = $1
  AND id = $2::text::uuid
`, groupID, signalIDParameter(id))
}

// unmanagedReceiver checks the receiver's actual owner scope.
func unmanagedReceiver(ctx context.Context, tx pgx.Tx, groupID, id string) error {
	return requireUnmanaged(ctx, tx, `
SELECT config_key IS NOT NULL
FROM receivers
WHERE group_id IS NOT DISTINCT FROM nullif($1, '')
  AND id = $2
`, groupID, id)
}

// unmanagedGroup protects the owning group against edits and cascading deletion.
func unmanagedGroup(ctx context.Context, tx pgx.Tx, id string) error {
	return requireUnmanaged(ctx, tx, `
SELECT config_key IS NOT NULL
FROM groups
WHERE id = $1
`, id)
}

// unmanagedSecret protects a credential's binding from replacement or deletion.
func unmanagedSecret(ctx context.Context, tx pgx.Tx, id string) error {
	return requireUnmanaged(ctx, tx, `
SELECT config_key IS NOT NULL
FROM secrets
WHERE id = $1
`, id)
}
