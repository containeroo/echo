package postgres

import (
	"context"
	"errors"
	"strings"

	"github.com/containeroo/echo/internal/accounts"
	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/internal/group"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	// organizationLockNamespace identifies the transaction advisory lock namespace for organization mutations.
	organizationLockNamespace int32 = 1846375902
)

// organizationQuery abstracts a database connection or transaction for permission checks.
type organizationQuery interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

// IsAdministrator reports the current enabled account's instance-wide role.
func (s *Store) IsAdministrator(ctx context.Context, actor string) (bool, error) {
	return isAdministrator(ctx, s.db, actor)
}

// isAdministrator resolves an administrator without trusting a session's cached privileges.
func isAdministrator(ctx context.Context, db organizationQuery, actor string) (bool, error) {
	if apitoken.FromContext(ctx).TokenID != "" {
		p, err := currentToken(ctx, db)
		return p.Kind == apitoken.Instance, err
	}
	var allowed bool
	err := db.QueryRow(ctx, `
SELECT EXISTS (
    SELECT 1
    FROM local_users
    WHERE username = $1 AND enabled AND is_admin
)
`, actor).Scan(&allowed)
	return allowed, err
}

// GroupRole resolves the current effective role, including administrator access.
func (s *Store) GroupRole(ctx context.Context, actor, id string) (group.Role, error) {
	return groupRole(ctx, s.db, actor, id)
}

// groupRole resolves permissions only for an existing group and enabled account.
func groupRole(ctx context.Context, db organizationQuery, actor, id string) (group.Role, error) {
	if apitoken.FromContext(ctx).TokenID != "" {
		return tokenGroupRole(ctx, db, id)
	}
	return accountGroupRole(ctx, db, actor, id)
}

// accountGroupRole checks live browser account membership.
func accountGroupRole(ctx context.Context, db organizationQuery, actor, id string) (group.Role, error) {
	var role group.Role
	err := db.QueryRow(ctx, `
SELECT CASE WHEN u.is_admin THEN 'manager' ELSE coalesce(m.role, '') END
FROM groups g
CROSS JOIN local_users u
LEFT JOIN group_members m ON m.user_id = u.id AND m.group_id = g.id
WHERE g.id = $1 AND u.username = $2 AND u.enabled
`, id, actor).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return role, err
}

// requireAdministrator rejects accounts without current instance administration privileges.
func requireAdministrator(ctx context.Context, db organizationQuery, actor string) error {
	allowed, err := isAdministrator(ctx, db, actor)
	if err != nil {
		return err
	}
	if !allowed {
		return group.ErrForbidden
	}

	return nil
}

// requireGroup checks the effective role for the selected group.
func requireGroup(ctx context.Context, db organizationQuery, actor, id string, required group.Role) error {
	role, err := groupRole(ctx, db, actor, id)
	if err != nil {
		return err
	}
	if !role.Allows(required) {
		return group.ErrForbidden
	}
	return nil
}

// organizationWrite serializes administrative mutations and locks the enabled actor for the transaction.
func (s *Store) organizationWrite(ctx context.Context, actor string, action func(pgx.Tx) error) error {
	if actor == "" && apitoken.FromContext(ctx).TokenID == "" {
		return group.ErrForbidden
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Organization mutations are short; pings and workers do not take this lock.
		if err := lockOrganization(ctx, tx); err != nil {
			return err
		}

		principal := apitoken.FromContext(ctx)
		if principal.TokenID != "" {
			return organizationTokenWrite(ctx, tx, principal.TokenID, action)
		}
		return organizationAccountWrite(ctx, tx, actor, action)
	})
}

// lockOrganization serializes provisioning with ordinary resource mutations.
func lockOrganization(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `
SELECT pg_advisory_xact_lock($1::int, 'groups'::regclass::oid::int)
`, organizationLockNamespace)
	return err
}

// organizationTokenWrite checks live token permissions before dispatching a mutation.
func organizationTokenWrite(ctx context.Context, tx pgx.Tx, tokenID string, action func(pgx.Tx) error) error {
	p, err := lockOrganizationToken(ctx, tx, tokenID)
	if err != nil {
		return err
	}

	if p.Kind != apitoken.Personal {
		return action(tx)
	}

	// Personal tokens must also pass the enabled-account check.
	return organizationAccountWrite(ctx, tx, p.Username, action)
}

// lockOrganizationToken locks the token and rejects expired or read-only credentials.
func lockOrganizationToken(ctx context.Context, tx pgx.Tx, tokenID string) (apitoken.Principal, error) {
	var readOnly bool
	err := tx.QueryRow(ctx, `
SELECT read_only
FROM api_tokens
WHERE id = $1
    AND (expires_at IS NULL OR expires_at > now())
FOR SHARE
`, tokenID).Scan(&readOnly)
	if errors.Is(err, pgx.ErrNoRows) || readOnly {
		return apitoken.Principal{}, group.ErrForbidden
	}
	if err != nil {
		return apitoken.Principal{}, err
	}

	return currentToken(ctx, tx)
}

// organizationAccountWrite locks and verifies the enabled actor before mutating resources.
func organizationAccountWrite(ctx context.Context, tx pgx.Tx, actor string, action func(pgx.Tx) error) error {
	var enabled bool
	err := tx.QueryRow(ctx, `
SELECT enabled
FROM local_users
WHERE username = $1
FOR SHARE
`, actor).Scan(&enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return group.ErrForbidden
	}
	if err != nil {
		return err
	}
	if !enabled {
		return group.ErrForbidden
	}

	return action(tx)
}

// Groups lists only the groups the current account may access.
func (s *Store) Groups(ctx context.Context, actor string) ([]group.Group, error) {
	return s.readGroups(ctx, actor, "", false)
}

// Group returns a single group visible to the current principal.
func (s *Store) Group(ctx context.Context, actor, id string) (group.Group, error) {
	if id == "" {
		return group.Group{}, group.ErrNotFound
	}
	return s.findGroup(ctx, actor, id, false)
}

// GroupByPath resolves a group slug or UUID under the same visibility rules.
func (s *Store) GroupByPath(ctx context.Context, actor, identifier string) (group.Group, error) {
	if identifier == "" {
		return group.Group{}, group.ErrNotFound
	}
	return s.findGroup(ctx, actor, identifier, true)
}

// findGroup reads a single visible group by its selected identifier type.
func (s *Store) findGroup(ctx context.Context, actor, id string, byPath bool) (group.Group, error) {
	rows, err := s.readGroups(ctx, actor, id, byPath)
	if err != nil {
		return group.Group{}, err
	}
	if len(rows) == 0 {
		return group.Group{}, group.ErrNotFound
	}
	return rows[0], nil
}

// readGroups shares the visibility predicate between list and single-record queries.
func (s *Store) readGroups(ctx context.Context, actor, id string, byPath bool) ([]group.Group, error) {
	query := `
SELECT
    g.id, g.name, g.slug,
    CASE WHEN u.is_admin THEN 'manager' ELSE m.role END,
    g.config_key IS NOT NULL, g.icon, g.icon_color
FROM groups g
CROSS JOIN local_users u
LEFT JOIN group_members m ON m.group_id = g.id AND m.user_id = u.id
WHERE u.username = $1 AND u.enabled AND (u.is_admin OR m.role IS NOT NULL)
`
	args := []any{actor}
	if principal := apitoken.FromContext(ctx); principal.TokenID != "" {
		query = tokenGroupSQL
		args = []any{principal.TokenID}
	}
	if id != "" {
		predicate := "AND g.id = $2\n"
		if byPath {
			predicate = "AND (g.id = $2 OR g.slug = $2)\n"
		}
		query += predicate
		args = append(args, id)
	}
	query += `
ORDER BY g.name, g.id
`
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}

	return pgx.CollectRows(rows, pgx.RowToStructByPos[group.Group])
}

// CreateGroup creates a group and returns its immutable identifier.
func (s *Store) CreateGroup(ctx context.Context, actor, name string) (string, error) {
	return s.SaveGroup(ctx, actor, "", name, nil)
}

// SaveGroup commits the group name and icon under the same permission and ownership checks.
func (s *Store) SaveGroup(ctx context.Context, actor, id, name string, artwork *group.Icon) (string, error) {
	name = strings.TrimSpace(name)
	if !group.ValidName(name) {
		return "", group.ErrInvalid
	}

	image, err := prepareGroupIcon(artwork)
	if err != nil {
		return "", err
	}

	var saved string
	err = s.organizationWrite(ctx, actor, func(tx pgx.Tx) error {
		if err := authorizeGroupSave(ctx, tx, actor, id); err != nil {
			return err
		}

		var err error
		saved, err = persistGroup(ctx, tx, id, name)
		if err != nil {
			return groupNameError(err)
		}
		if artwork == nil {
			return nil
		}
		return saveGroupIcon(ctx, tx, saved, image)
	})
	if err != nil {
		return "", err
	}
	return saved, nil
}

// authorizeGroupSave requires instance administration for creation and group management for changes.
func authorizeGroupSave(ctx context.Context, tx pgx.Tx, actor, id string) error {
	if id == "" {
		return requireAdministrator(ctx, tx, actor)
	}
	if err := requireGroup(ctx, tx, actor, id, group.Manager); err != nil {
		return err
	}
	return unmanagedGroup(ctx, tx, id)
}

// persistGroup creates or renames a group under the caller's organization lock.
func persistGroup(ctx context.Context, tx pgx.Tx, id, name string) (string, error) {
	if id != "" {
		err := tx.QueryRow(ctx, `
UPDATE groups
SET name = $2
WHERE id = $1
RETURNING id
`, id, name).Scan(&id)
		return id, err
	}

	slug, err := availableGroupSlug(ctx, tx, name)
	if err != nil {
		return "", err
	}
	err = tx.QueryRow(ctx, `
INSERT INTO groups (name, slug)
VALUES ($1, $2)
RETURNING id
`, name, slug).Scan(&id)
	return id, err
}

// availableGroupSlug chooses a unique suggestion under the organization write lock.
func availableGroupSlug(ctx context.Context, tx pgx.Tx, name string) (string, error) {
	base := group.SlugFromName(name, "group")
	for number := 1; ; number++ {
		candidate := group.SlugCandidate(base, number)
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM groups WHERE slug = $1)", candidate).Scan(&exists); err != nil {
			return "", err
		}
		if !exists {
			return candidate, nil
		}
	}
}

// RenameGroup changes a group display name without changing its identifier.
func (s *Store) RenameGroup(ctx context.Context, actor, id, name string) error {
	if id == "" {
		return group.ErrInvalid
	}
	_, err := s.SaveGroup(ctx, actor, id, name, nil)
	return err
}

// DeleteGroup removes the group's signals, receivers, history and memberships.
func (s *Store) DeleteGroup(ctx context.Context, actor, id string) error {
	return s.organizationWrite(ctx, actor, func(tx pgx.Tx) error {
		if err := requireAdministrator(ctx, tx, actor); err != nil {
			return err
		}

		if err := unmanagedGroup(ctx, tx, id); err != nil {
			return err
		}
		result, err := tx.Exec(ctx, `
DELETE FROM groups
WHERE id = $1
`, id)
		if err != nil {
			return err
		}
		if result.RowsAffected() == 0 {
			return group.ErrInvalid
		}
		return nil
	})
}

// Members lists group memberships for a manager without exposing account credentials.
func (s *Store) Members(ctx context.Context, actor, id string) ([]group.Membership, error) {
	if err := requireGroup(ctx, s.db, actor, id, group.Manager); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
SELECT u.username, m.role,
       COALESCE(NULLIF(u.display_name_override, ''), NULLIF(u.display_name, ''), '')
FROM group_members m
JOIN local_users u ON u.id = m.user_id
WHERE m.group_id = $1
ORDER BY u.username
`, id)
	if err != nil {
		return nil, err
	}

	return pgx.CollectRows(rows, pgx.RowToStructByPos[group.Membership])
}

// SetMembership adds, changes or removes a group role without granting instance administration.
func (s *Store) SetMembership(ctx context.Context, actor, id, username string, role group.Role) error {
	if apitoken.FromContext(ctx).TokenID != "" {
		return group.ErrForbidden
	}

	if role != "" && !role.Allows(group.Viewer) {
		return group.ErrInvalid
	}

	return s.organizationWrite(ctx, actor, func(tx pgx.Tx) error {
		if err := requireGroup(ctx, tx, actor, id, group.Manager); err != nil {
			return err
		}
		if role == "" {
			_, err := tx.Exec(ctx, `
DELETE FROM group_members
WHERE group_id = $1
    AND user_id = (
        SELECT id
        FROM local_users
        WHERE username = $2
    )
`, id, username)
			return err
		}
		result, err := tx.Exec(ctx, `
INSERT INTO group_members (group_id, user_id, role)
SELECT $1, id, $3
FROM local_users
WHERE username = $2 AND enabled
ON CONFLICT (group_id, user_id) DO UPDATE
SET role = excluded.role
`, id, username, role)
		if err != nil {
			return err
		}

		if result.RowsAffected() == 0 {
			return group.ErrInvalid
		}

		return nil
	})
}

// SetAdministrator changes a non-founder account's instance role atomically.
func (s *Store) SetAdministrator(ctx context.Context, actor, username string, enabled bool) error {
	if apitoken.FromContext(ctx).TokenID != "" {
		return group.ErrForbidden
	}
	return s.organizationWrite(ctx, actor, func(tx pgx.Tx) error {
		if err := requireAdministrator(ctx, tx, actor); err != nil {
			return err
		}
		result, err := tx.Exec(ctx, `
UPDATE local_users
SET is_admin = $3
WHERE username = $2 AND username <> $1 AND id <> 1 AND enabled
`, actor, username, enabled)
		if err != nil {
			return err
		}
		if result.RowsAffected() == 0 {
			return accounts.ErrNotFound
		}
		return nil
	})
}

// uniqueViolationSQLState identifies a PostgreSQL unique constraint violation.
const uniqueViolationSQLState = "23505"

// groupNameError maps duplicate group names and slugs to safe validation failures.
func groupNameError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolationSQLState {
		return group.ErrInvalid
	}
	return err
}
