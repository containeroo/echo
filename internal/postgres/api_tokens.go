package postgres

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/internal/group"
	"github.com/jackc/pgx/v5"
)

// tokenLastUseUpdateInterval throttles persisted API token last-use timestamps.
const tokenLastUseUpdateInterval = "5 minutes"

// tokenPrincipalSQL loads only active machine identities and current personal owners.
const tokenPrincipalSQL = `
SELECT
    t.id,
    t.owner_type,
    coalesce(u.username, ''),
    coalesce(t.group_id, ''),
    t.read_only,
    t.all_groups
FROM api_tokens t
LEFT JOIN local_users u ON u.id = t.user_id
WHERE (t.expires_at IS NULL OR t.expires_at > now())
    AND (t.owner_type <> 'user' OR u.enabled)
`

// scanPrincipal maps a missing token to a safe authentication failure.
func scanPrincipal(row pgx.Row) (apitoken.Principal, error) {
	var p apitoken.Principal
	err := row.Scan(
		&p.TokenID,
		&p.Kind,
		&p.Username,
		&p.GroupID,
		&p.ReadOnly,
		&p.AllGroups,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, apitoken.ErrCredentials
	}
	return p, err
}

// AuthenticateToken resolves an active digest and throttles last-use updates.
func (s *Store) AuthenticateToken(ctx context.Context, digest []byte) (apitoken.Principal, error) {
	p, err := scanPrincipal(s.db.QueryRow(ctx, tokenPrincipalSQL+`
    AND t.token_hash = $1
`, digest))
	if err != nil {
		return p, err
	}
	_, err = s.db.Exec(ctx, `
UPDATE api_tokens
SET last_used_at = now()
WHERE id = $1
    AND (last_used_at IS NULL OR last_used_at < now() - $2::text::interval)
`, p.TokenID, tokenLastUseUpdateInterval)
	return p, err
}

// currentToken rechecks token expiry, revocation and account status at authorization time.
func currentToken(ctx context.Context, db organizationQuery) (apitoken.Principal, error) {
	p, err := scanPrincipal(db.QueryRow(ctx, tokenPrincipalSQL+`
    AND t.id = $1
`, apitoken.FromContext(ctx).TokenID))
	if errors.Is(err, apitoken.ErrCredentials) {
		return p, group.ErrForbidden
	}
	return p, err
}

// tokenGroupSQL evaluates ownership, selected scope, account status and live memberships together.
const tokenGroupSQL = `
SELECT
    g.id,
    g.name,
    g.slug,
    CASE
        WHEN t.read_only THEN 'viewer'
        WHEN t.owner_type = 'instance' THEN 'manager'
        WHEN t.owner_type = 'group' OR u.is_admin OR m.role IN ('manager', 'member') THEN 'member'
        ELSE 'viewer'
    END AS role,
    g.config_key IS NOT NULL AS managed,
    g.icon,
    g.icon_color
FROM api_tokens t
CROSS JOIN groups g
LEFT JOIN local_users u ON u.id = t.user_id
LEFT JOIN group_members m ON m.group_id = g.id AND m.user_id = u.id
WHERE t.id = $1
    AND (t.expires_at IS NULL OR t.expires_at > now())
    AND (
        t.owner_type = 'instance'
        OR (t.owner_type = 'group' AND t.group_id = g.id)
        OR (
            t.owner_type = 'user'
            AND u.enabled
            AND (u.is_admin OR m.role IS NOT NULL)
            AND (
                t.all_groups OR EXISTS (
                    SELECT 1
                    FROM api_token_groups a
                    WHERE a.token_id = t.id AND a.group_id = g.id
                )
            )
        )
    )
`

// tokenGroupRole derives the effective current resource role for a machine identity.
func tokenGroupRole(ctx context.Context, db organizationQuery, id string) (group.Role, error) {
	var g group.Group
	err := db.QueryRow(ctx, tokenGroupSQL+`
    AND g.id = $2
`, apitoken.FromContext(ctx).TokenID, id).Scan(&g.ID, &g.Name, &g.Slug, &g.Role, &g.Managed, &g.Icon, &g.IconColor)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return g.Role, err
}

// authorizeTokenManagement permits only browser owners, group managers or instance administrators.
func authorizeTokenManagement(ctx context.Context, db organizationQuery, actor string, kind apitoken.Kind, groupID string) error {
	if apitoken.FromContext(ctx).TokenID != "" || actor == "" {
		return group.ErrForbidden
	}

	switch kind {
	case apitoken.Personal:
		var enabled bool
		if err := db.QueryRow(ctx, `
SELECT EXISTS (
    SELECT 1
    FROM local_users
    WHERE username = $1 AND enabled
)
`, actor).Scan(&enabled); err != nil {
			return err
		}
		if enabled {
			return nil
		}
	case apitoken.Group:
		return requireGroup(ctx, db, actor, groupID, group.Manager)
	case apitoken.Instance, apitoken.AllKinds:
		return requireAdministrator(ctx, db, actor)
	}
	return group.ErrForbidden
}

// CreateToken persists a generated digest and returns its plaintext exactly once.
func (s *Store) CreateToken(ctx context.Context, actor string, input apitoken.Input) (entry apitoken.Entry, token string, err error) {
	if err := input.Validate(time.Now()); err != nil {
		return apitoken.Entry{}, "", err
	}

	token, digest, err := apitoken.Generate()
	if err != nil {
		return apitoken.Entry{}, "", err
	}

	err = s.organizationWrite(ctx, actor, func(tx pgx.Tx) error {
		if err := authorizeTokenCreation(ctx, tx, actor, input); err != nil {
			return err
		}
		if err := insertToken(ctx, tx, actor, input, digest, &entry); err != nil {
			return err
		}
		return assignTokenGroups(ctx, tx, entry.ID, input.GroupIDs)
	})
	if err != nil {
		return apitoken.Entry{}, "", err
	}
	entry.Kind = input.Kind
	entry.Name = strings.TrimSpace(input.Name)
	entry.Description = input.Description
	entry.GroupID = input.GroupID
	entry.ReadOnly = input.ReadOnly
	entry.AllGroups = input.AllGroups
	entry.GroupIDs = input.GroupIDs
	entry.CreatedBy = actor
	entry.ExpiresAt = input.ExpiresAt
	if input.Kind == apitoken.Personal {
		entry.Username = actor
	}
	return entry, token, nil
}

// authorizeTokenCreation verifies token ownership and all explicitly selected groups.
func authorizeTokenCreation(ctx context.Context, tx pgx.Tx, actor string, input apitoken.Input) error {
	if err := authorizeTokenManagement(ctx, tx, actor, input.Kind, input.GroupID); err != nil {
		return err
	}
	for _, id := range input.GroupIDs {
		if err := requireGroup(ctx, tx, actor, id, group.Viewer); err != nil {
			return err
		}
	}
	return nil
}

// insertToken persists the credential digest and captures database-generated metadata.
func insertToken(ctx context.Context, tx pgx.Tx, actor string, input apitoken.Input, digest []byte, entry *apitoken.Entry) error {
	return tx.QueryRow(ctx, `
INSERT INTO api_tokens (
    owner_type,
    user_id,
    group_id,
    name,
    description,
    token_hash,
    read_only,
    all_groups,
    created_by,
    expires_at
)
VALUES (
    $1,
    CASE WHEN $1 = 'user' THEN (
        SELECT id
        FROM local_users
        WHERE username = $2
    ) END,
    nullif($3, ''),
    $4,
    $5,
    $6,
    $7,
    $8,
    (
        SELECT id
        FROM local_users
        WHERE username = $2
    ),
    $9
)
RETURNING id, created_at
`,
		input.Kind,
		actor,
		input.GroupID,
		strings.TrimSpace(input.Name),
		input.Description,
		digest,
		input.ReadOnly,
		input.AllGroups,
		input.ExpiresAt,
	).Scan(
		&entry.ID,
		&entry.CreatedAt,
	)
}

// assignTokenGroups persists explicit group selections in the token creation transaction.
func assignTokenGroups(ctx context.Context, tx pgx.Tx, tokenID string, groupIDs []string) error {
	for _, id := range groupIDs {
		if _, err := tx.Exec(ctx, `
INSERT INTO api_token_groups (token_id, group_id)
VALUES ($1, $2)
ON CONFLICT DO NOTHING
`, tokenID, id); err != nil {
			return err
		}
	}
	return nil
}

// Tokens lists only metadata within a browser management scope; AllKinds selects administrator oversight.
func (s *Store) Tokens(ctx context.Context, actor string, kind apitoken.Kind, groupID string) ([]apitoken.Entry, error) {
	if err := authorizeTokenManagement(ctx, s.db, actor, kind, groupID); err != nil {
		return nil, err
	}

	rows, err := s.db.Query(ctx, `
SELECT
    t.id,
    t.owner_type,
    coalesce(u.username, ''),
    coalesce(t.group_id, ''),
    coalesce(g.name, ''),
    t.name,
    t.description,
    t.read_only,
    t.all_groups,
    ARRAY (
        SELECT group_id
        FROM api_token_groups
        WHERE token_id = t.id
        ORDER BY group_id
    ),
    coalesce(c.username, ''),
    t.created_at,
    t.expires_at,
    t.last_used_at
FROM api_tokens t
LEFT JOIN local_users u ON u.id = t.user_id
LEFT JOIN local_users c ON c.id = t.created_by
LEFT JOIN groups g ON g.id = t.group_id
WHERE $1 = 'all' OR (
    t.owner_type = $1
    AND ($1 <> 'user' OR u.username = $2)
    AND ($1 <> 'group' OR t.group_id = $3)
)
ORDER BY t.created_at DESC, t.id
`, kind, actor, groupID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[apitoken.Entry])
}

// RevokeToken deletes a credential only inside its authorized browser management scope.
func (s *Store) RevokeToken(ctx context.Context, actor string, kind apitoken.Kind, groupID, id string) error {
	return s.organizationWrite(ctx, actor, func(tx pgx.Tx) error {
		if err := authorizeTokenManagement(ctx, tx, actor, kind, groupID); err != nil {
			return err
		}

		result, err := tx.Exec(ctx, `
DELETE FROM api_tokens t
WHERE t.id = $4
    AND (
        $1 = 'all' OR (
            t.owner_type = $1
            AND ($1 <> 'user' OR t.user_id = (
                SELECT id
                FROM local_users
                WHERE username = $2
            ))
            AND ($1 <> 'group' OR t.group_id = $3)
        )
    )
`,
			kind,
			actor,
			groupID,
			id,
		)
		if err != nil {
			return err
		}

		if result.RowsAffected() == 0 {
			return apitoken.ErrNotFound
		}

		return nil
	})
}
