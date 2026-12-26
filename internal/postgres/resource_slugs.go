package postgres

import (
	"context"
	"slices"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
)

// signalSlugQuery checks the destination group's browser namespace.
const signalSlugQuery = `
SELECT EXISTS (
    SELECT 1
    FROM signals
    WHERE group_id = $1
      AND slug = $2
)
`

// receiverSlugQuery checks the group or global receiver namespace.
const receiverSlugQuery = `
SELECT EXISTS (
    SELECT 1
    FROM receivers
    WHERE group_id IS NOT DISTINCT FROM nullif($1, '')
      AND slug = $2
)
`

// pingAliasQuery checks the instance-wide ping namespace.
const pingAliasQuery = `
SELECT EXISTS (
    SELECT 1
    FROM signals
    WHERE ping_alias = $2
      AND $1::text = ''
)
`

// reservedResourceSlug reports names that overlap static browser routes.
func reservedResourceSlug(slug string) bool {
	return slices.Contains([]string{"new", "configure", "preview", "move", "delete"}, slug)
}

// availableResourceSlug allocates a candidate while the organization write lock is held.
func availableResourceSlug(ctx context.Context, tx pgx.Tx, query, scope, base string, browser bool) (string, error) {
	for number := 1; ; number++ {
		candidate := group.SlugCandidate(base, number)
		if browser && reservedResourceSlug(candidate) {
			continue
		}
		var exists bool
		if err := tx.QueryRow(ctx, query, scope, candidate).Scan(&exists); err != nil {
			return "", err
		}
		if !exists {
			return candidate, nil
		}
	}
}

// allocateSignalSlugs allocates scoped browser identifiers and optional global ping aliases.
func allocateSignalSlugs(ctx context.Context, tx pgx.Tx, groupID string, m signal.SaveRequest) (string, string, error) {
	base := group.SlugFromName(m.Title, "signal")
	slug, err := availableResourceSlug(ctx, tx, signalSlugQuery, groupID, base, true)
	if err != nil {
		return "", "", err
	}
	if !m.AutoPingAlias {
		return slug, m.PingAlias, nil
	}
	alias, err := availableResourceSlug(ctx, tx, pingAliasQuery, "", base, false)
	if err != nil {
		return "", "", err
	}
	return slug, alias, nil
}
