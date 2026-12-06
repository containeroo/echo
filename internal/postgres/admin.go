package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/containeroo/echo/internal/accounts"
)

// SetupRequired reports whether the local administrator has not been created.
func (s *Store) SetupRequired(ctx context.Context) (bool, error) {
	var required bool
	err := s.db.QueryRow(ctx, `
SELECT NOT EXISTS (
    SELECT 1
    FROM local_users
)
`).Scan(&required)

	return required, err
}

// CreateInitialAdministrator atomically creates the sole bootstrap administrator.
func (s *Store) CreateInitialAdministrator(ctx context.Context, username, passwordHash string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) // nolint:errcheck

	result, err := tx.Exec(ctx, `
INSERT INTO local_users (id, username, is_admin)
VALUES (1, $1, true)
ON CONFLICT (id) DO NOTHING
`, username)
	if err != nil {
		return fmt.Errorf("create initial administrator: %w", err)
	}

	created := result.RowsAffected()
	if created == 0 {
		return accounts.ErrSetupComplete
	}

	if _, err := tx.Exec(ctx, `
INSERT INTO local_credentials (username, password_hash)
VALUES ($1, $2)
`, username, passwordHash); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// LookupCredential returns the persisted bcrypt hash for the local administrator.
func (s *Store) LookupCredential(ctx context.Context, username string) (string, error) {
	var hash string
	err := s.db.QueryRow(ctx, `
SELECT password_hash
FROM local_credentials
JOIN local_users USING (username)
WHERE username = $1
  AND enabled
`, username).Scan(&hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", accounts.ErrNotFound
	}

	return hash, err
}

// ChangePassword atomically replaces the administrator's password and revokes that user's local sessions.
func (s *Store) ChangePassword(ctx context.Context, username, previousHash, passwordHash string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin password update: %w", err)
	}
	defer tx.Rollback(ctx) // nolint:errcheck

	// Compare the previous hash in SQL to prevent a concurrent password change from being overwritten.
	result, err := tx.Exec(ctx, `
UPDATE local_credentials
SET password_hash = $1
WHERE username = $2
  AND password_hash = $3
  AND EXISTS (
    SELECT 1
    FROM local_users u
    WHERE u.username = local_credentials.username
      AND u.enabled
)
`, passwordHash, username, previousHash)
	if err != nil {
		return fmt.Errorf("update password: %w", err)
	}

	updated := result.RowsAffected()
	if updated == 0 {
		return accounts.ErrNotFound
	}

	if err := revokeUserSessions(ctx, tx, username); err != nil {
		return fmt.Errorf("revoke administrator sessions: %w", err)
	}

	return tx.Commit(ctx)
}
