package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/containeroo/echo/internal/accounts"
)

// CreateSession stores only Appkit's purpose-separated token hash.
func (s *Store) CreateSession(ctx context.Context, hash string, user accounts.User, expires time.Time) error {
	// Prune expired records during session creation to keep the store bounded.
	if _, err := s.db.Exec(ctx, `
DELETE FROM sessions
WHERE expires_at <= $1
`, time.Now().UnixNano()); err != nil {
		return fmt.Errorf("prune expired sessions: %w", err)
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) // nolint:errcheck

	_, err = tx.Exec(ctx, `
INSERT INTO sessions (token_hash, username, is_local, expires_at)
VALUES ($1, $2, $3, $4)
`,
		hash,
		user.Name,
		user.Local,
		expires.UnixNano(),
	)
	if err != nil {
		return err
	}

	if !user.Local {
		// Bind external sessions to the verified identity, not just a reusable username.
		_, err = tx.Exec(ctx, `
INSERT INTO session_links (token_hash, issuer, subject)
VALUES ($1, $2, $3)
`, hash, user.Issuer, user.Subject)
		if err != nil {
			return err
		}
	}

	return tx.Commit(ctx)
}

// LookupSession resolves an unexpired session; local users must still exist.
func (s *Store) LookupSession(ctx context.Context, hash string) (accounts.User, error) {
	var user accounts.User
	var local bool
	err := s.db.QueryRow(ctx, `
SELECT
    s.username,
    s.is_local,
    COALESCE(l.issuer, ''),
    COALESCE(l.subject, '')
FROM sessions s
JOIN local_users u
ON u.username = s.username
  AND u.enabled
LEFT JOIN session_links l
ON l.token_hash = s.token_hash
LEFT JOIN identity_links i
ON i.issuer = l.issuer
  AND i.subject = l.subject
  AND i.username = s.username
WHERE s.token_hash = $1
  AND s.expires_at > $2
  AND ((s.is_local
          AND EXISTS (
            SELECT 1
            FROM local_credentials c
            WHERE c.username = s.username)
    )
      OR (NOT s.is_local
          AND i.username IS NOT NULL)
)
`, hash, time.Now().UnixNano()).Scan(
		&user.Name,
		&local,
		&user.Issuer,
		&user.Subject,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return accounts.User{}, accounts.ErrNotFound
	}

	if err != nil {
		return accounts.User{}, fmt.Errorf("lookup session: %w", err)
	}

	user.Local = local

	return user, nil
}

// RevokeSession deletes the stored hash, making that bearer token invalid.
func (s *Store) RevokeSession(ctx context.Context, hash string) error {
	_, err := s.db.Exec(ctx, `
DELETE FROM sessions
WHERE token_hash = $1
`, hash)

	return err
}
