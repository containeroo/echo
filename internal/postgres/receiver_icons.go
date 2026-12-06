package postgres

import (
	"context"
	"errors"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
)

// ReceiverIcon returns image bytes only to an enabled browser account with live read access.
func (s *Store) ReceiverIcon(ctx context.Context, id string) (data []byte, contentType string, err error) {
	scope := group.FromContext(ctx)
	err = s.db.QueryRow(ctx, `
SELECT r.icon_content, r.icon_content_type
FROM receivers r
JOIN local_users u ON u.username = $2 AND u.enabled
WHERE r.id = $1 AND r.icon = 'custom'
  AND (u.is_admin OR EXISTS (
    SELECT 1 FROM group_members gm
    WHERE gm.user_id = u.id AND (r.group_id IS NULL OR gm.group_id = r.group_id)
  ))
`, id, scope.Actor).Scan(&data, &contentType)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", signal.ErrUnknown
	}
	return data, contentType, err
}
