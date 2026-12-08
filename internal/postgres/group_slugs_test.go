package postgres

import (
	"log/slog"
	"testing"

	"github.com/containeroo/echo/internal/group"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGroupSlugs(t *testing.T) {
	t.Parallel()
	t.Run("unique suggestions and explicit changes preserve identity", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := t.Context()
		first := createGroup(t, s, "Home Infrastructure")
		second := createGroup(t, s, "Home-Infrastructure")
		g, err := s.Group(ctx, "admin", first)
		require.NoError(t, err)
		assert.Equal(t, "home-infrastructure", g.Slug)
		g2, err := s.Group(ctx, "admin", second)
		require.NoError(t, err)
		assert.Equal(t, "home-infrastructure-2", g2.Slug)
		_, err = s.CreateGroupWithSlug(ctx, "admin", "Duplicate slug", g.Slug)
		assert.ErrorIs(t, err, group.ErrSlugTaken)
		_, err = s.CreateGroupWithSlug(ctx, "admin", "Bad slug", "../hq")
		assert.ErrorIs(t, err, group.ErrInvalidSlug)
		require.NoError(t, s.RenameGroup(ctx, "admin", first, "Renamed"))
		g, err = s.GroupByPath(ctx, "admin", "home-infrastructure")
		require.NoError(t, err)
		assert.Equal(t, first, g.ID)
		assert.Equal(t, "Renamed", g.Name)
		require.NoError(t, s.SetGroupSlug(ctx, "admin", first, "hq"))
		g, err = s.GroupByPath(ctx, "admin", "hq")
		require.NoError(t, err)
		assert.Equal(t, first, g.ID)
		legacy, err := s.GroupByPath(ctx, "admin", first)
		require.NoError(t, err)
		assert.Equal(t, g, legacy)
		_, err = s.Group(ctx, "admin", "hq")
		assert.ErrorIs(t, err, group.ErrNotFound)
		_, err = s.GroupByPath(ctx, "admin", "home-infrastructure")
		assert.ErrorIs(t, err, group.ErrNotFound)
		require.NoError(t, s.CreateLocalUser(ctx, "alice", "hash"))
		_, err = s.GroupByPath(ctx, "alice", "hq")
		assert.ErrorIs(t, err, group.ErrNotFound)
		require.NoError(t, s.SetMembership(ctx, "admin", first, "alice", group.Viewer))
		visible, err := s.GroupByPath(ctx, "alice", "hq")
		require.NoError(t, err)
		assert.Equal(t, group.Viewer, visible.Role)
		assert.ErrorIs(t, s.SetGroupSlug(ctx, "alice", first, "other"), group.ErrForbidden)
	})
	t.Run("upgrade backfills existing groups", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := t.Context()
		// Recreate the pre-slug schema inside this test's disposable schema only.
		_, err := s.db.Exec(ctx, `ALTER TABLE groups DROP COLUMN slug;
DELETE FROM echo_schema_migrations WHERE version = 5;
INSERT INTO groups (id, name) VALUES
 ('00000000-0000-0000-0000-000000000001', 'HQ'),
 ('00000000-0000-0000-0000-000000000002', 'hq'),
 ('00000000-0000-0000-0000-000000000003', '🌍');`)
		require.NoError(t, err)
		require.NoError(t, s.Migrate(ctx, slog.Default()))
		first, err := s.GroupByPath(ctx, "admin", "hq")
		require.NoError(t, err)
		assert.Equal(t, "00000000-0000-0000-0000-000000000001", first.ID)
		second, err := s.GroupByPath(ctx, "admin", "hq-2")
		require.NoError(t, err)
		assert.Equal(t, "00000000-0000-0000-0000-000000000002", second.ID)
		fallback, err := s.GroupByPath(ctx, "admin", "group")
		require.NoError(t, err)
		assert.Equal(t, "00000000-0000-0000-0000-000000000003", fallback.ID)
		require.NoError(t, s.Migrate(ctx, slog.Default()))
	})
}
