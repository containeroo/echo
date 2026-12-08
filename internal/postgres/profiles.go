package postgres

import (
	"context"
	"errors"

	"github.com/containeroo/echo/internal/accounts"
	"github.com/jackc/pgx/v5"
)

// AccountProfile reads the current presentation fields of an enabled account.
func (s *Store) AccountProfile(ctx context.Context, username string) (accounts.Profile, error) {
	var profile accounts.Profile
	err := s.db.QueryRow(ctx, `
SELECT email, display_name, display_name_override
FROM local_users WHERE username = $1 AND enabled
`, username).Scan(&profile.Email, &profile.DisplayName, &profile.DisplayNameOverride)
	if errors.Is(err, pgx.ErrNoRows) {
		return accounts.Profile{}, accounts.ErrNotFound
	}
	return profile, err
}

// SyncExternalProfile updates changed provider fields without overwriting the user's override.
func (s *Store) SyncExternalProfile(ctx context.Context, link accounts.IdentityLink, email, name string) error {
	_, err := s.db.Exec(ctx, `
UPDATE local_users u
SET email = COALESCE(NULLIF($4, ''), u.email),
    display_name = COALESCE(NULLIF($5, ''), u.display_name)
WHERE u.username = $1 AND u.enabled
  AND EXISTS (SELECT 1 FROM identity_links i WHERE i.username = u.username AND i.issuer = $2 AND i.subject = $3)
  AND (($4 <> '' AND u.email <> $4) OR ($5 <> '' AND u.display_name <> $5))
`, link.Username, link.Issuer, link.Subject, email, name)
	return err
}

// SaveDisplayNameOverride changes only the account's optional presentation preference.
func (s *Store) SaveDisplayNameOverride(ctx context.Context, username, name string) error {
	result, err := s.db.Exec(ctx, `
UPDATE local_users SET display_name_override = $2 WHERE username = $1 AND enabled
`, username, name)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return accounts.ErrNotFound
	}
	return nil
}
