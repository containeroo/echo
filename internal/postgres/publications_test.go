package postgres

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/internal/status"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPublicationLifecycle(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	reader := s.StatusReader()
	g := createGroup(t, s, "Internal")
	ctx := scoped(t, "admin", g)
	record := createSignal(t, s, ctx, signal.SaveRequest{Title: "Sensitive", ExpectedEvery: time.Hour})
	require.NoError(t, reader.Ready(ctx))

	settings, err := s.Publication(ctx, record.ID)
	require.NoError(t, err)
	assert.Equal(t, status.Private, settings.Visibility)
	_, err = reader.Lookup(ctx, record.ID, false)
	require.ErrorIs(t, err, status.ErrNotFound)

	settings = status.Settings{Visibility: status.Unlisted, Label: "Backup"}
	require.NoError(t, s.SetPublication(ctx, record.ID, settings, false))
	unlisted, err := s.Publication(ctx, record.ID)
	require.NoError(t, err)
	require.NotEqual(t, record.ID, unlisted.Key)
	item, err := reader.Lookup(ctx, unlisted.Key, true)
	require.NoError(t, err)
	assert.Equal(t, "Backup", item.Label)
	assert.Equal(t, "waiting", item.State)
	assert.Nil(t, item.Availability)
	_, err = reader.Group(ctx, unlisted.GroupKey)
	require.ErrorIs(t, err, status.ErrNotFound)

	require.NoError(t, s.Ping(ctx, record.ID, ""))
	settings.Visibility = status.Public
	require.NoError(t, s.SetPublication(ctx, record.ID, settings, false))
	items, err := reader.Group(ctx, unlisted.GroupKey)
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, "active", items[0].State)
	item, err = reader.Lookup(ctx, unlisted.Key, true)
	require.NoError(t, err)
	require.NotNil(t, item.Availability)
	assert.Equal(t, 100.0, *item.Availability)

	settings.Visibility = status.Unlisted
	require.NoError(t, s.SetPublication(ctx, record.ID, settings, false))
	_, err = reader.Lookup(ctx, unlisted.Key, false)
	require.ErrorIs(t, err, status.ErrNotFound)
	fresh, err := s.Publication(ctx, record.ID)
	require.NoError(t, err)
	require.NoError(t, s.SetPublication(ctx, record.ID, settings, true))
	_, err = reader.Lookup(ctx, fresh.Key, false)
	require.ErrorIs(t, err, status.ErrNotFound)

	rotated, err := s.Publication(ctx, record.ID)
	require.NoError(t, err)
	require.NoError(t, s.SetPublication(ctx, record.ID, status.Settings{Visibility: status.Private}, false))
	_, err = reader.Lookup(ctx, rotated.Key, false)
	require.ErrorIs(t, err, status.ErrNotFound)
}

func TestPublicationScope(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	source := createGroup(t, s, "A")
	destination := createGroup(t, s, "B")
	ctx := scoped(t, "admin", source)
	record := createSignal(t, s, ctx, signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour})
	settings := status.Settings{Visibility: status.Public, Label: "Backup"}

	require.NoError(t, s.CreateLocalUser(ctx, "alice", "hash"))
	require.NoError(t, s.SetMembership(ctx, "admin", source, "alice", group.Member))
	member := scoped(t, "alice", source)
	require.ErrorIs(t, s.SetPublication(member, record.ID, settings, false), group.ErrForbidden)
	_, err := s.Publication(member, record.ID)
	require.ErrorIs(t, err, group.ErrForbidden)

	other := scoped(t, "admin", destination)
	require.ErrorIs(t, s.SetPublication(other, record.ID, settings, false), signal.ErrUnknown)
	require.NoError(t, s.SetPublication(ctx, record.ID, settings, false))
	saved, err := s.Publication(ctx, record.ID)
	require.NoError(t, err)

	require.NoError(t, s.MoveSignal(ctx, "admin", source, destination, record.ID, nil))
	_, err = s.StatusReader().Lookup(ctx, saved.Key, false)
	require.ErrorIs(t, err, status.ErrNotFound)
}
