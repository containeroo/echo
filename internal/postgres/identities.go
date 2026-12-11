package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/containeroo/echo/internal/accounts"
)

// UnlinkIdentity drops the mapping and invalidates sessions bound to it by foreign key.
func (s *Store) UnlinkIdentity(ctx context.Context, link accounts.IdentityLink) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) // nolint:errcheck

	result, err := tx.Exec(ctx, `
DELETE FROM identity_links
WHERE issuer = $1
  AND subject = $2
  AND username = $3
`, link.Issuer, link.Subject, link.Username)
	if err != nil {
		return err
	}

	n := result.RowsAffected()
	if n == 0 {
		return accounts.ErrNotFound
	}

	if _, err := tx.Exec(ctx, `
INSERT INTO revoked_identities (issuer, subject)
VALUES ($1, $2)
ON CONFLICT DO NOTHING
`, link.Issuer, link.Subject); err != nil {
		return err
	}

	// Removing session_links by cascade invalidates the associated sessions.
	return tx.Commit(ctx)
}

// ResolveIdentity finds the enabled local account owning a verified identity.
func (s *Store) ResolveIdentity(ctx context.Context, issuer, subject string) (string, error) {
	var name string
	err := s.db.QueryRow(ctx, `
SELECT username
FROM identity_links
JOIN local_users USING (username)
WHERE issuer = $1
  AND subject = $2
  AND enabled
`, issuer, subject).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", accounts.ErrNotFound
	}

	return name, err
}

// IdentityLinks lists the explicit mappings displayed in the administration directory.
func (s *Store) IdentityLinks(ctx context.Context, issuer string) ([]accounts.IdentityLink, error) {
	rows, err := s.db.Query(ctx, `
SELECT username, issuer, subject
FROM identity_links
WHERE issuer = $1
ORDER BY username, subject
`, issuer)
	if err != nil {
		return nil, err
	}
	defer rows.Close() // nolint:errcheck

	var links []accounts.IdentityLink
	for rows.Next() {
		var link accounts.IdentityLink
		if err := rows.Scan(&link.Username, &link.Issuer, &link.Subject); err != nil {
			return nil, err
		}

		links = append(links, link)
	}

	return links, rows.Err()
}

// PendingIdentities lists unresolved sign-ins scoped to a single provider.
func (s *Store) PendingIdentities(ctx context.Context, issuer string) ([]string, error) {
	rows, err := s.db.Query(ctx, `
SELECT subject
FROM pending_identities
WHERE issuer = $1
ORDER BY subject
`, issuer)
	if err != nil {
		return nil, err
	}
	defer rows.Close() // nolint:errcheck

	var subjects []string
	for rows.Next() {
		var subject string
		if err := rows.Scan(&subject); err != nil {
			return nil, err
		}

		subjects = append(subjects, subject)
	}

	return subjects, rows.Err()
}

// ApproveIdentity links a pending verified subject to an enabled account and consumes its request atomically.
func (s *Store) ApproveIdentity(ctx context.Context, link accounts.IdentityLink) error {
	result, err := s.db.Exec(ctx, `
INSERT INTO identity_links (issuer, subject, username)
SELECT p.issuer, p.subject, u.username
FROM pending_identities p
CROSS JOIN local_users u
WHERE p.issuer = $1
  AND p.subject = $2
  AND u.username = $3
  AND u.enabled
`, link.Issuer, link.Subject, link.Username)
	if err != nil {
		return err
	}

	count := result.RowsAffected()
	if count == 0 {
		return accounts.ErrNotFound
	}

	return err
}

// ResolveExternalAccount resolves approved identities or provisions eligible passwordless accounts.
func (s *Store) ResolveExternalAccount(
	ctx context.Context,
	link accounts.IdentityLink,
	fallback string,
	registration bool,
) (string, error) {
	// Existing linked users take the read-only path on every proxy request.
	name, err := s.ResolveIdentity(ctx, link.Issuer, link.Subject)
	if err == nil {
		return name, nil
	}

	if !errors.Is(err, accounts.ErrNotFound) {
		return "", err
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx) // nolint:errcheck

	// Serialize concurrent first sign-ins for the same verified identity.
	if _, err := tx.Exec(ctx, `
SELECT pg_advisory_xact_lock(hashtext($1), hashtext($2))
`, link.Issuer, link.Subject); err != nil {
		return "", err
	}

	return resolveLockedExternalAccount(ctx, tx, link, fallback, registration)
}

// resolveLockedExternalAccount rechecks ownership and provisions or records a pending identity under the transaction lock.
func resolveLockedExternalAccount(
	ctx context.Context,
	tx pgx.Tx,
	link accounts.IdentityLink,
	fallback string,
	registration bool,
) (string, error) {
	name, linked, err := linkedExternalAccount(ctx, tx, link)
	if err != nil {
		return "", err
	}
	if linked {
		return name, nil
	}

	var eligible bool
	if err := tx.QueryRow(ctx, `
SELECT EXISTS (
    SELECT 1
    FROM local_users
    WHERE id = 1
)
  AND NOT EXISTS (
    SELECT 1
    FROM revoked_identities
    WHERE issuer = $1
      AND subject = $2
)
`, link.Issuer, link.Subject).Scan(&eligible); err != nil {
		return "", err
	}

	if registration && eligible {
		return provisionExternalAccount(ctx, tx, link, fallback)
	}
	return recordPendingIdentity(ctx, tx, link)
}

// linkedExternalAccount distinguishes an unlinked identity from a disabled linked account.
func linkedExternalAccount(ctx context.Context, tx pgx.Tx, link accounts.IdentityLink) (string, bool, error) {
	var name string
	var enabled bool
	err := tx.QueryRow(ctx, `
SELECT username, enabled
FROM identity_links
JOIN local_users USING (username)
WHERE issuer = $1
  AND subject = $2
`, link.Issuer, link.Subject).Scan(&name, &enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if !enabled {
		return "", true, accounts.ErrNotFound
	}
	return name, true, nil
}

// provisionExternalAccount tries the verified username and its fallback before recording a pending request.
func provisionExternalAccount(
	ctx context.Context,
	tx pgx.Tx,
	link accounts.IdentityLink,
	fallback string,
) (string, error) {
	// A username collision never grants ownership of an existing account.
	err := insertExternalAccount(ctx, tx, link)
	if errors.Is(err, accounts.ErrUsernameTaken) && link.Username != fallback {
		link.Username = fallback
		err = insertExternalAccount(ctx, tx, link)
	}

	if errors.Is(err, accounts.ErrUsernameTaken) {
		return recordPendingIdentity(ctx, tx, link)
	}
	if err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return link.Username, nil
}

// recordPendingIdentity records the verified subject for approval and commits the transaction.
func recordPendingIdentity(ctx context.Context, tx pgx.Tx, link accounts.IdentityLink) (string, error) {
	if _, err := tx.Exec(ctx, `
INSERT INTO pending_identities (issuer, subject)
SELECT $1, $2
WHERE EXISTS (
    SELECT 1
    FROM local_users
    WHERE id = 1
)
ON CONFLICT DO NOTHING
`, link.Issuer, link.Subject); err != nil {
		return "", err
	}

	if err := tx.Commit(ctx); err != nil {
		return "", err
	}

	return "", accounts.ErrNotFound
}

// ApproveExternalAccount creates a passwordless account for a previously verified pending subject.
func (s *Store) ApproveExternalAccount(ctx context.Context, link accounts.IdentityLink) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) // nolint:errcheck

	var pending bool
	if err := tx.QueryRow(ctx, `
SELECT EXISTS (
    SELECT 1
    FROM pending_identities
    WHERE issuer = $1
      AND subject = $2
)
  AND EXISTS (
    SELECT 1
    FROM local_users
    WHERE id = 1
)
`, link.Issuer, link.Subject).Scan(&pending); err != nil {
		return err
	}

	if !pending {
		return accounts.ErrNotFound
	}

	if err := insertExternalAccount(ctx, tx, link); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// insertExternalAccount creates the account and mapping in the caller's transaction.
func insertExternalAccount(ctx context.Context, tx pgx.Tx, link accounts.IdentityLink) error {
	result, err := tx.Exec(ctx, `
INSERT INTO local_users (username)
VALUES ($1)
ON CONFLICT (username) DO NOTHING
`, link.Username)
	if err != nil {
		return err
	}

	count := result.RowsAffected()
	if count == 0 {
		return accounts.ErrUsernameTaken
	}

	_, err = tx.Exec(ctx, `
INSERT INTO identity_links (issuer, subject, username)
VALUES ($1, $2, $3)
`, link.Issuer, link.Subject, link.Username)

	return err
}
