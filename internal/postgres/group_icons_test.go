package postgres

import (
	"testing"

	"github.com/containeroo/echo/internal/group"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPrepareGroupIcon(t *testing.T) {
	t.Parallel()

	_, err := prepareGroupIcon(&group.Icon{ID: "slack"})
	assert.ErrorIs(t, err, group.ErrInvalid)
	_, err = prepareGroupIcon(&group.Icon{ID: "server", Color: "#123456"})
	require.NoError(t, err)
	_, err = prepareGroupIcon(&group.Icon{Color: "#zzzzzz"})
	assert.ErrorIs(t, err, group.ErrInvalid)
	_, err = prepareGroupIcon(&group.Icon{ID: "unknown-image"})
	assert.ErrorIs(t, err, group.ErrInvalid)
	_, err = prepareGroupIcon(&group.Icon{ID: "custom", Data: []byte("<svg><script/></svg>")})
	assert.ErrorIs(t, err, group.ErrInvalid)
}

func TestGroupIcon(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	upload := &group.Icon{ID: "custom", Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><circle r="3"/></svg>`)}
	id, err := s.SaveGroup(t.Context(), "admin", "", "Infrastructure", upload)
	require.NoError(t, err)
	ctx := scoped(t, "admin", id)
	require.NoError(t, s.RenameGroup(ctx, "admin", id, "Production"))
	data, kind, err := s.GroupIcon(ctx, id)
	require.NoError(t, err)
	assert.NotEmpty(t, data)
	assert.Equal(t, "image/svg+xml", kind)
	require.NoError(t, s.CreateLocalUser(ctx, "alice", "hash"))
	viewer := scoped(t, "alice", id)
	_, _, err = s.GroupIcon(viewer, id)
	assert.ErrorIs(t, err, group.ErrNotFound)
	require.NoError(t, s.SetMembership(ctx, "admin", id, "alice", group.Viewer))
	_, _, err = s.GroupIcon(viewer, id)
	require.NoError(t, err)
	_, err = s.SaveGroup(ctx, "admin", id, "Production", &group.Icon{Color: "#123456"})
	require.NoError(t, err)
	_, _, err = s.GroupIcon(ctx, id)
	assert.ErrorIs(t, err, group.ErrNotFound)
	g, err := s.Group(ctx, "admin", id)
	require.NoError(t, err)
	assert.Equal(t, "#123456", g.IconColor)
}
