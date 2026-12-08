package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/containeroo/echo/internal/accounts"
	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/internal/group"
)

// LocalUsers lists accounts without exposing credential material.
func (s *Store) LocalUsers(ctx context.Context) ([]accounts.LocalUser, error) {
	rows, err := s.db.Query(ctx, `
SELECT
    u.username,
    u.email,
    u.display_name,
    u.display_name_override,
    u.enabled,
    u.id = 1,
    u.is_admin,
    c.username IS NOT NULL,
    EXISTS (
        SELECT 1
        FROM identity_links i
        WHERE i.username = u.username
    )
FROM local_users u
LEFT JOIN local_credentials c USING (username)
ORDER BY username
`)
	if err != nil {
		return nil, err
	}
	defer rows.Close() // nolint:errcheck

	var users []accounts.LocalUser
	for rows.Next() {
		var u accounts.LocalUser
		if err := rows.Scan(
			&u.Username,
			&u.Profile.Email,
			&u.Profile.DisplayName,
			&u.Profile.DisplayNameOverride,
			&u.Enabled,
			&u.Founder,
			&u.Admin,
			&u.HasLocalCredentials,
			&u.HasExternalIdentity,
		); err != nil {
			return nil, err
		}

		users = append(users, u)
	}

	return users, rows.Err()
}

// CreateLocalUser persists an additional account after initial setup.
func (s *Store) CreateLocalUser(ctx context.Context, name, hash string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) // nolint:errcheck

	result, err := tx.Exec(ctx, `
INSERT INTO local_users (username)
SELECT $1
WHERE EXISTS (
    SELECT 1
    FROM local_users
    WHERE id = 1
)
ON CONFLICT (username) DO NOTHING
`, name)
	if err != nil {
		return err
	}

	count := result.RowsAffected()
	if count == 0 {
		return accounts.ErrUsernameTaken
	}

	if _, err := tx.Exec(ctx, `
INSERT INTO local_credentials (username, password_hash)
VALUES ($1, $2)
`, name, hash); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// SetLocalAccess updates an additional account and invalidates its sessions when disabled.
func (s *Store) SetLocalAccess(ctx context.Context, actor, name string, enabled bool) error {
	if apitoken.FromContext(ctx).TokenID != "" {
		return group.ErrForbidden
	}
	return s.organizationWrite(ctx, actor, func(tx pgx.Tx) error {
		if err := requireAdministrator(ctx, tx, actor); err != nil {
			return err
		}
		result, err := tx.Exec(ctx, `
UPDATE local_users
SET enabled = $1
WHERE username = $2
  AND id <> 1
  AND username <> $3
`, enabled, name, actor)
		if err != nil {
			return err
		}
		if result.RowsAffected() == 0 {
			return accounts.ErrNotFound
		}

		if enabled {
			return nil
		}
		_, err = tx.Exec(ctx, `
DELETE FROM sessions
WHERE username = $1
`, name)
		return err
	})
}

// revokeUserSessions removes sessions for one local identity in the credential transaction.
func revokeUserSessions(ctx context.Context, tx pgx.Tx, name string) error {
	_, err := tx.Exec(ctx, `
DELETE FROM sessions
WHERE is_local
  AND username = $1
`, name)

	return err
}
