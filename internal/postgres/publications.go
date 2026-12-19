package postgres

import (
	"context"
	"errors"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/internal/status"
	"github.com/jackc/pgx/v5"
)

// Publication reads sharing links only after checking the manager's current scope.
func (s *Store) Publication(ctx context.Context, id string) (status.Settings, error) {
	scope := group.FromContext(ctx)
	if err := requireGroup(ctx, s.db, scope.Actor, scope.GroupID, group.Manager); err != nil {
		return status.Settings{}, err
	}

	var settings status.Settings
	err := s.db.QueryRow(ctx, `
SELECT CASE WHEN p.listed THEN 'public' ELSE 'unlisted' END,
       p.label, p.public_key::text, g.status_key::text
FROM status_publications p
JOIN groups g ON g.id = p.group_id
WHERE p.signal_id = $1::text::uuid AND p.group_id = $2
`, id, scope.GroupID).Scan(&settings.Visibility, &settings.Label, &settings.Key, &settings.GroupKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return status.Settings{Visibility: status.Private}, nil
	}
	return settings, err
}

// SetPublication serializes sharing with group changes and verifies signal ownership.
func (s *Store) SetPublication(ctx context.Context, id string, settings status.Settings, rotate bool) error {
	if !settings.Valid() {
		return signal.ErrInvalid
	}

	scope := group.FromContext(ctx)
	return s.organizationWrite(ctx, scope.Actor, func(tx pgx.Tx) error {
		if err := requireGroup(ctx, tx, scope.Actor, scope.GroupID, group.Manager); err != nil {
			return err
		}

		if err := lockSignal(ctx, tx, scope.GroupID, id); err != nil {
			return err
		}

		if settings.Visibility == status.Private {
			_, err := tx.Exec(ctx, `
DELETE FROM status_publications
WHERE signal_id = $1::text::uuid AND group_id = $2
`, id, scope.GroupID)
			return err
		}

		// Previously listed links must not reveal a newly unlisted publication.
		_, err := tx.Exec(ctx, `
INSERT INTO status_publications AS p (signal_id, group_id, label, listed)
VALUES ($1::text::uuid, $2, $3, $4)
ON CONFLICT (signal_id) DO UPDATE SET
    label = excluded.label,
    listed = excluded.listed,
    public_key = CASE
        WHEN $5 OR (p.listed AND NOT excluded.listed) THEN gen_random_uuid()
        ELSE p.public_key
    END
`, id, scope.GroupID, settings.Label, settings.Visibility == status.Public, rotate)
		return err
	})
}
