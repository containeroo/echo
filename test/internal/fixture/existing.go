package fixture

import (
	"context"
	"errors"

	"github.com/containeroo/echo/internal/postgres"
)

// existingFixture rejects incomplete examples and aliases belonging to unrelated resources.
func existingFixture(ctx context.Context, tx *postgres.ResourceTransaction, d definitions, prefix string) (bool, error) {
	groups, err := countGroups(ctx, tx, d, prefix)
	if err != nil {
		return false, err
	}

	aliases, matched, err := countSignals(ctx, tx, d, prefix)
	if err != nil {
		return false, err
	}

	receivers, err := countReceivers(ctx, tx, d, prefix)
	if err != nil {
		return false, err
	}

	if groups == 0 && aliases == 0 {
		return false, nil
	}

	if groups == len(d.Groups) && aliases == len(d.Signals) && matched == len(d.Signals) && receivers == len(d.Receivers) {
		return true, nil
	}

	return false, errors.New("partial fixture or conflicting names/aliases; remove only the conflicting demo resources before reseeding")
}

// countGroups detects name collisions even when the case differs.
func countGroups(ctx context.Context, tx *postgres.ResourceTransaction, d definitions, prefix string) (int, error) {
	var total int
	for _, name := range d.Groups {
		var count int

		err := tx.QueryRow(ctx, `
			SELECT count(*)
			FROM groups
			WHERE lower(name) = lower($1)
		`, prefix+name).Scan(&count)
		if err != nil {
			return 0, err
		}

		total += count
	}

	return total, nil
}

// countSignals distinguishes occupied aliases from those in the expected fixture groups.
func countSignals(ctx context.Context, tx *postgres.ResourceTransaction, d definitions, prefix string) (int, int, error) {
	var aliases, matched int
	for _, definition := range d.Signals {
		var count, owned int

		err := tx.QueryRow(ctx, `
			SELECT count(*), count(*) FILTER (WHERE g.name = $2)
			FROM signals s
			JOIN groups g ON g.id = s.group_id
			WHERE s.ping_alias = $1
		`, definition.Spec.PingAlias, prefix+definition.Group).Scan(&count, &owned)
		if err != nil {
			return 0, 0, err
		}

		aliases += count
		matched += owned
	}

	return aliases, matched, nil
}

// countReceivers verifies that every expected group-local receiver is present.
func countReceivers(ctx context.Context, tx *postgres.ResourceTransaction, d definitions, prefix string) (int, error) {
	var total int
	for _, definition := range d.Receivers {
		var count int

		err := tx.QueryRow(ctx, `
			SELECT count(*)
			FROM receivers r
			JOIN groups g ON g.id = r.group_id
			WHERE g.name = $1 AND r.name = $2
		`, prefix+definition.Group, definition.Name).Scan(&count)
		if err != nil {
			return 0, err
		}

		total += count
	}

	return total, nil
}
