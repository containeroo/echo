package postgres

import (
	"context"
	"errors"

	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Secrets returns credential metadata only to authorized receiver editors.
func (s *Store) Secrets(ctx context.Context) ([]secret.Entry, error) {
	return s.readSecrets(ctx, "")
}

// SecretMetadata reads one credential's metadata without accessing its value.
func (s *Store) SecretMetadata(ctx context.Context, name string) (secret.Entry, error) {
	if !secret.ValidName(name) {
		return secret.Entry{}, secret.ErrUnavailable
	}
	rows, err := s.readSecrets(ctx, name)
	if err != nil {
		return secret.Entry{}, err
	}
	if len(rows) == 0 {
		return secret.Entry{}, secret.ErrUnavailable
	}
	return rows[0], nil
}

// readSecrets shares the metadata projection and scope checks between reads.
func (s *Store) readSecrets(ctx context.Context, name string) ([]secret.Entry, error) {
	scope := group.FromContext(ctx)
	if err := authorizeSecretMetadata(ctx, s.db, scope); err != nil {
		return nil, err
	}
	query := `
SELECT s.name, s.source, count(r.id),
       jsonb_agg(jsonb_build_object('id', r.id, 'name', r.name, 'slug', r.slug) ORDER BY r.name, r.id)
           FILTER (WHERE r.id IS NOT NULL),
       s.config_key IS NOT NULL
FROM secrets s
LEFT JOIN receiver_secret_refs ref ON ref.secret_id = s.id
LEFT JOIN receivers r ON r.id = ref.receiver_id AND r.group_id IS NOT DISTINCT FROM s.group_id
WHERE s.group_id IS NOT DISTINCT FROM nullif($1, '')
`
	args := []any{scope.GroupID}
	if name != "" {
		query += `
AND s.name = $2
`
		args = append(args, name)
	}
	query += `
GROUP BY s.id
ORDER BY s.name
`
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[secret.Entry])
}

// SecretValue returns a stored credential or binding only to an authorized editor in its scope.
func (s *Store) SecretValue(ctx context.Context, name string) (string, error) {
	if apitoken.FromContext(ctx).TokenID != "" {
		return "", group.ErrForbidden
	}
	if !secret.ValidName(name) {
		return "", secret.ErrInvalid
	}

	scope := group.FromContext(ctx)
	var value string
	err := s.organizationWrite(ctx, scope.Actor, func(tx pgx.Tx) error {
		if err := authorizeReceiverWrite(ctx, tx, scope); err != nil {
			return err
		}

		var id string
		var source secret.Source
		var sealed []byte
		err := tx.QueryRow(ctx, `
SELECT id, source, encrypted_value
FROM secrets
WHERE group_id IS NOT DISTINCT FROM nullif($1, '') AND name = $2
`, scope.GroupID, name).Scan(&id, &source, &sealed)
		if errors.Is(err, pgx.ErrNoRows) {
			return secret.ErrUnavailable
		}
		if err != nil {
			return err
		}
		if err := authorizeSecretSource(ctx, tx, scope, source); err != nil {
			return err
		}

		value, err = s.openSecret(id, scope.GroupID, name, source, sealed)
		return err
	})
	if err != nil {
		return "", err
	}

	return value, nil
}

// secretContext separates credential ciphertext from receiver settings and binds it to its identity.
func secretContext(id, groupID, name string, source secret.Source) []byte {
	return []byte("secret\x00" + id + "\x00" + groupID + "\x00" + name + "\x00" + string(source))
}

// CreateSecret stores an immutable scoped name and encrypted credential or deployment binding.
func (s *Store) CreateSecret(ctx context.Context, input secret.Input) error {
	if err := secret.Validate(input); err != nil {
		return err
	}
	scope := group.FromContext(ctx)
	return s.organizationWrite(ctx, scope.Actor, func(tx pgx.Tx) error {
		if err := authorizeReceiverWrite(ctx, tx, scope); err != nil {
			return err
		}
		if err := authorizeSecretSource(ctx, tx, scope, input.Source); err != nil {
			return err
		}
		_, err := s.persistSecret(ctx, tx, scope.GroupID, "", input)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == uniqueViolationSQLState {
			return secret.ErrExists
		}
		return err
	})
}

// persistSecret encrypts a new or replacement credential using its scoped immutable identity.
// Callers authorize the operation and decide whether the source may change.
func (s *Store) persistSecret(ctx context.Context, tx pgx.Tx, groupID, id string, input secret.Input) (string, error) {
	created := id == ""
	if created {
		if err := checkGroupQuota(ctx, tx, groupID, s.quotas.Secrets, secretQuotaSQL); err != nil {
			return "", err
		}
		if err := tx.QueryRow(ctx, `
SELECT gen_random_uuid()::text
`).Scan(&id); err != nil {
			return "", err
		}
	}

	sealed := s.cipher.Seal(nil, nil, []byte(input.Value), secretContext(id, groupID, input.Name, input.Source))
	if created {
		_, err := tx.Exec(ctx, `
INSERT INTO secrets (id, group_id, name, source, encrypted_value)
VALUES ($1, nullif($2, ''), $3, $4, $5)
`, id, groupID, input.Name, input.Source, sealed)
		return id, err
	}

	err := tx.QueryRow(ctx, `
UPDATE secrets
SET source = $4, encrypted_value = $5, updated_at = now()
WHERE id = $1 AND group_id IS NOT DISTINCT FROM nullif($2, '') AND name = $3
RETURNING id
`, id, groupID, input.Name, input.Source, sealed).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", secret.ErrUnavailable
	}
	return id, err
}

// authorizeSecretSource requires administrator access for deployment bindings after scope authorization.
func authorizeSecretSource(ctx context.Context, tx pgx.Tx, scope group.Scope, source secret.Source) error {
	if source != secret.Encrypted {
		return requireAdministrator(ctx, tx, scope.Actor)
	}
	return nil
}

// writableSecret checks scope before lookup and rejects configuration-managed secrets.
func writableSecret(ctx context.Context, tx pgx.Tx, scope group.Scope, name string) (string, secret.Source, error) {
	if err := authorizeReceiverWrite(ctx, tx, scope); err != nil {
		return "", "", err
	}

	id, source, err := scopedSecretIdentity(ctx, tx, scope.GroupID, name)
	if err != nil {
		return "", "", err
	}
	if err := authorizeSecretSource(ctx, tx, scope, source); err != nil {
		return "", "", err
	}
	if err := unmanagedSecret(ctx, tx, id); err != nil {
		return "", "", err
	}

	return id, source, nil
}

// RotateSecret replaces a credential without changing its name or source.
func (s *Store) RotateSecret(ctx context.Context, name, value string) error {
	scope := group.FromContext(ctx)
	return s.organizationWrite(ctx, scope.Actor, func(tx pgx.Tx) error {
		id, source, err := writableSecret(ctx, tx, scope, name)
		if err != nil {
			return err
		}

		input := secret.Input{
			Name:   name,
			Source: source,
			Value:  value,
		}
		if err := secret.Validate(input); err != nil {
			return err
		}
		_, err = s.persistSecret(ctx, tx, scope.GroupID, id, input)
		return err
	})
}

// DeleteSecret removes an unused credential and refuses referenced credentials.
func (s *Store) DeleteSecret(ctx context.Context, name string) error {
	scope := group.FromContext(ctx)
	return s.organizationWrite(ctx, scope.Actor, func(tx pgx.Tx) error {
		id, _, err := writableSecret(ctx, tx, scope, name)
		if err != nil {
			return err
		}

		var used bool
		if err := tx.QueryRow(ctx, `
SELECT EXISTS (
    SELECT 1
    FROM receiver_secret_refs
    WHERE secret_id = $1
)
`, id).Scan(&used); err != nil {
			return err
		}
		if used {
			return secret.ErrInUse
		}
		_, err = tx.Exec(ctx, `
DELETE FROM secrets
WHERE id = $1
`, id)
		return err
	})
}

// scopedSecretIdentity finds a credential only within the explicitly authorized scope.
func scopedSecretIdentity(ctx context.Context, tx pgx.Tx, groupID, name string) (string, secret.Source, error) {
	var id string
	var source secret.Source
	err := tx.QueryRow(ctx, `
SELECT id, source
FROM secrets
WHERE group_id IS NOT DISTINCT FROM nullif($1, '') AND name = $2
`, groupID, name).Scan(&id, &source)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", secret.ErrUnavailable
	}
	return id, source, err
}

// syncReceiverSecrets replaces dependency rows in the same transaction as the receiver settings.
func syncReceiverSecrets(ctx context.Context, tx pgx.Tx, groupID string, r signal.Receiver) error {
	names, err := signal.ReceiverSecretNames(r)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
DELETE FROM receiver_secret_refs
WHERE receiver_id = $1
`, r.ID); err != nil {
		return err
	}
	for name := range names {
		id, _, err := scopedSecretIdentity(ctx, tx, groupID, name)
		if errors.Is(err, secret.ErrUnavailable) {
			return signal.InvalidField("", "A referenced secret does not exist in this receiver's scope.")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
INSERT INTO receiver_secret_refs (receiver_id, secret_id)
VALUES ($1, $2)
`, r.ID, id); err != nil {
			return err
		}
	}
	return nil
}

// resolveReceiverSecrets reads only declared dependencies in the receiver's scope at delivery time.
func (s *Store) resolveReceiverSecrets(ctx context.Context, tx pgx.Tx, r signal.Receiver) (resolved signal.Receiver, usedSecrets bool, err error) {
	values := make(map[string]string) // resolve each credential once per attempt, even when referenced by several fields
	resolved, err = signal.ResolveReceiverSecrets(r, func(_, value string) (string, error) {
		return secret.Expand(value, func(name string) (string, error) {
			if cached, ok := values[name]; ok {
				return cached, nil
			}
			result, err := s.readReceiverSecret(ctx, tx, r, name)
			if err != nil {
				return "", err
			}
			values[name] = result
			return result, nil
		})
	})
	if err == nil {
		err = signal.ValidateResolvedPresetVariables(resolved.Settings)
	}
	return resolved, len(values) > 0, err
}

// readReceiverSecret authenticates one encrypted dependency and resolves its selected source.
func (s *Store) readReceiverSecret(ctx context.Context, tx pgx.Tx, r signal.Receiver, name string) (string, error) {
	var id string
	var source secret.Source
	var sealed []byte
	err := tx.QueryRow(ctx, `
SELECT s.id, s.source, s.encrypted_value
FROM secrets s
JOIN receiver_secret_refs ref ON ref.secret_id = s.id
WHERE ref.receiver_id = $1 AND s.name = $2
  AND s.group_id IS NOT DISTINCT FROM nullif($3, '')
`, r.ID, name, r.GroupID).Scan(&id, &source, &sealed)
	if err != nil {
		return "", secret.ErrUnavailable
	}
	binding, err := s.openSecret(id, r.GroupID, name, source, sealed)
	if err != nil {
		return "", err
	}
	return secret.Read(source, binding)
}

// openSecret authenticates the stored value against its immutable identity before returning it.
func (s *Store) openSecret(id, groupID, name string, source secret.Source, sealed []byte) (string, error) {
	if len(sealed) < s.cipher.Overhead() {
		return "", secret.ErrUnavailable
	}
	plain, err := s.cipher.Open(nil, nil, sealed, secretContext(id, groupID, name, source))
	if err != nil {
		return "", secret.ErrUnavailable
	}
	return string(plain), nil
}

// authorizeSecretMetadata permits API read scopes without exposing credential values.
func authorizeSecretMetadata(ctx context.Context, db organizationQuery, scope group.Scope) error {
	p := apitoken.FromContext(ctx)
	if !isGroupTokenRequest(p, scope) {
		return authorizeReceiverWrite(ctx, db, scope)
	}

	if err := requireGroup(ctx, db, scope.Actor, scope.GroupID, group.Viewer); err != nil {
		return err
	}

	if p.Kind != apitoken.Personal {
		return nil
	}

	role, err := accountGroupRole(ctx, db, p.Username, scope.GroupID)
	if err != nil {
		return err
	}

	if !role.Allows(group.Member) {
		return group.ErrForbidden
	}

	return nil
}

// isGroupTokenRequest identifies token-authenticated requests scoped to a concrete group.
func isGroupTokenRequest(p apitoken.Principal, scope group.Scope) bool {
	return p.TokenID != "" && !scope.Global && scope.GroupID != ""
}
