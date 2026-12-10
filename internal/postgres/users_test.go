package postgres

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/accounts"
	"github.com/containeroo/echo/internal/group"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSetLocalAccess(t *testing.T) {
	t.Parallel()

	t.Run("nonadministrator cannot disable another account", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := t.Context()
		require.NoError(t, s.CreateLocalUser(ctx, "alice", "hash"))
		require.NoError(t, s.CreateLocalUser(ctx, "bob", "hash"))
		require.ErrorIs(t, s.SetLocalAccess(ctx, "alice", "bob", false), group.ErrForbidden)
		_, err := s.LookupCredential(ctx, "bob")
		require.NoError(t, err)
	})

	t.Run("founder cannot be disabled", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := t.Context()
		require.ErrorIs(t, s.SetLocalAccess(ctx, "admin", "admin", false), accounts.ErrNotFound)
		_, err := s.LookupCredential(ctx, "admin")
		require.NoError(t, err)
	})

	t.Run("reenabling account does not resurrect revoked sessions", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := t.Context()
		require.NoError(t, s.CreateLocalUser(ctx, "alice", "hash"))
		require.NoError(t, s.CreateSession(ctx, "alice-session", accounts.User{Name: "alice", Local: true}, time.Now().Add(time.Hour)))
		require.NoError(t, s.SetLocalAccess(ctx, "admin", "alice", false))
		_, err := s.LookupCredential(ctx, "alice")
		require.ErrorIs(t, err, accounts.ErrNotFound)
		_, err = s.LookupSession(ctx, "alice-session")
		require.ErrorIs(t, err, accounts.ErrNotFound)
		require.NoError(t, s.SetLocalAccess(ctx, "admin", "alice", true))
		hash, err := s.LookupCredential(ctx, "alice")
		require.NoError(t, err)
		assert.Equal(t, "hash", hash)
		_, err = s.LookupSession(ctx, "alice-session")
		require.ErrorIs(t, err, accounts.ErrNotFound)
	})
}
