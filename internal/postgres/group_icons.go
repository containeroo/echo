package postgres

import (
	"context"
	"errors"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/icon"
	"github.com/jackc/pgx/v5"
)

// groupImage contains normalized bytes ready for storage.
type groupImage struct {
	group.Icon
	// contentType is determined from decoded bytes.
	contentType string
}

// prepareGroupIcon validates uploads before taking the organization lock.
func prepareGroupIcon(input *group.Icon) (groupImage, error) {
	if input == nil {
		return groupImage{}, nil
	}
	if !group.ValidColor(input.Color) || (input.ID == icon.Custom && input.Color != "") {
		return groupImage{}, group.ErrInvalid
	}
	if input.ID != icon.Custom {
		if len(input.Data) != 0 || !group.BuiltinIcon(input.ID) {
			return groupImage{}, group.ErrInvalid
		}
		return groupImage{Icon: *input}, nil
	}

	image := groupImage{ID: icon.Custom}
	if len(input.Data) == 0 {
		return image, nil
	}
	data, kind, err := icon.Normalize(input.Data)
	if err != nil {
		return groupImage{}, group.ErrInvalid
	}
	image.Data, image.contentType = data, kind
	return image, nil
}

// saveGroupIcon preserves an existing upload only when the group already owns one.
func saveGroupIcon(ctx context.Context, tx pgx.Tx, id string, image groupImage) error {
	tag, err := tx.Exec(ctx, `
UPDATE groups
SET icon = $2,
    icon_color = $3,
    icon_content = CASE WHEN $2 = 'custom' AND $4::bytea IS NULL THEN icon_content ELSE $4 END,
    icon_content_type = CASE WHEN $2 = 'custom' AND $4::bytea IS NULL THEN icon_content_type ELSE nullif($5, '') END
WHERE id = $1 AND ($2 <> 'custom' OR $4::bytea IS NOT NULL OR icon = 'custom')
`, id, image.ID, image.Color, image.Data, image.contentType)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return group.ErrInvalid
	}
	return nil
}

// GroupIcon checks live membership before returning uploaded artwork.
func (s *Store) GroupIcon(ctx context.Context, id string) ([]byte, string, error) {
	var data []byte
	var kind string
	err := s.db.QueryRow(ctx, `
SELECT g.icon_content, g.icon_content_type
FROM groups g
JOIN local_users u ON u.username = $2 AND u.enabled
WHERE g.id = $1 AND g.icon = 'custom'
    AND (u.is_admin OR EXISTS (
        SELECT 1 FROM group_members m WHERE m.group_id = g.id AND m.user_id = u.id
    ))
`, id, group.FromContext(ctx).Actor).Scan(&data, &kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", group.ErrNotFound
	}
	return data, kind, err
}
