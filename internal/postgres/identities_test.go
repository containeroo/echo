package postgres

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/accounts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIdentityMapping(t *testing.T) {
	t.Parallel()

	t.Run("unlink invalidates provider sessions", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := t.Context()
		link := accounts.IdentityLink{
			Issuer:   "proxy",
			Subject:  "external",
			Username: "admin",
		}
		_, err := s.ResolveExternalAccount(ctx, link, "fallback", false)
		require.ErrorIs(t, err, accounts.ErrNotFound)
		require.NoError(t, s.ApproveIdentity(ctx, link))

		name, err := s.ResolveIdentity(ctx, link.Issuer, link.Subject)
		require.NoError(t, err)
		assert.Equal(t, "admin", name)

		createSessionErr := s.CreateSession(
			ctx,
			"token",
			accounts.User{
				Name:    name,
				Issuer:  link.Issuer,
				Subject: link.Subject,
			},
			time.Now().Add(time.Hour),
		)
		require.NoError(t, createSessionErr)

		_, err = s.LookupSession(ctx, "token")
		require.NoError(t, err)
		require.NoError(t, s.UnlinkIdentity(ctx, link))

		_, err = s.LookupSession(ctx, "token")
		assert.ErrorIs(t, err, accounts.ErrNotFound)
	})
}

func TestResolveExternalAccount(t *testing.T) {
	t.Parallel()

	t.Run("disabled identity cannot provision a replacement account", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := t.Context()
		link := accounts.IdentityLink{
			Issuer:   "proxy",
			Subject:  "external",
			Username: "alice",
		}
		name, err := s.ResolveExternalAccount(ctx, link, "fallback", true)
		require.NoError(t, err)
		assert.Equal(t, "alice", name)
		require.NoError(t, s.SetLocalAccess(ctx, "admin", "alice", false))

		link.Username = "replacement"
		name, err = s.ResolveExternalAccount(ctx, link, "fallback", true)
		require.ErrorIs(t, err, accounts.ErrNotFound)
		assert.Empty(t, name)

		pending, err := s.PendingIdentities(ctx, link.Issuer)
		require.NoError(t, err)
		assert.Empty(t, pending)
		require.NoError(t, s.SetLocalAccess(ctx, "admin", "alice", true))
		name, err = s.ResolveExternalAccount(ctx, link, "fallback", true)
		require.NoError(t, err)
		assert.Equal(t, "alice", name)
	})
}
