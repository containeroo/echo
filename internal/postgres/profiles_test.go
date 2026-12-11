package postgres

import (
	"testing"

	"github.com/containeroo/echo/internal/accounts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAccountProfile(t *testing.T) {
	t.Parallel()

	t.Run("provider metadata preserves user override and nonblank prior claims", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := t.Context()
		link := accounts.IdentityLink{
			Username: "alice",
			Issuer:   "issuer",
			Subject:  "subject",
		}
		name, err := s.ResolveExternalAccount(ctx, link, "fallback", true)
		require.NoError(t, err)
		require.Equal(t, "alice", name)
		require.NoError(t, s.SyncExternalProfile(ctx, link, "alice@example.test", "Alice Provider"))
		require.NoError(t, s.SaveDisplayNameOverride(ctx, "alice", "Alice Preferred"))
		require.NoError(t, s.SyncExternalProfile(ctx, link, "", "Alice Renamed"))
		profile, err := s.AccountProfile(ctx, "alice")
		require.NoError(t, err)
		assert.Equal(t, accounts.Profile{
			Email:               "alice@example.test",
			DisplayName:         "Alice Renamed",
			DisplayNameOverride: "Alice Preferred",
		}, profile)
		require.NoError(t, s.SaveDisplayNameOverride(ctx, "alice", ""))
		profile, err = s.AccountProfile(ctx, "alice")
		require.NoError(t, err)
		assert.Equal(t, "Alice Renamed", profile.Label("alice"))
	})

	t.Run("unlinked subject cannot modify another account", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := t.Context()
		require.NoError(t, s.CreateLocalUser(ctx, "alice", "hash"))
		link := accounts.IdentityLink{
			Username: "alice",
			Issuer:   "issuer",
			Subject:  "unlinked-subject",
		}
		require.NoError(t, s.SyncExternalProfile(ctx, link, "other@example.test", "Other"))
		profile, err := s.AccountProfile(ctx, "alice")
		require.NoError(t, err)
		assert.Equal(t, accounts.Profile{}, profile)
	})

	t.Run("disabled account cannot be read or change override", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := t.Context()
		require.NoError(t, s.CreateLocalUser(ctx, "alice", "hash"))
		require.NoError(t, s.SetLocalAccess(ctx, "admin", "alice", false))
		_, err := s.AccountProfile(ctx, "alice")
		require.ErrorIs(t, err, accounts.ErrNotFound)
		require.ErrorIs(t, s.SaveDisplayNameOverride(ctx, "alice", "Alice"), accounts.ErrNotFound)
	})
}
