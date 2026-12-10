package postgres

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/accounts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChangePassword(t *testing.T) {
	t.Parallel()

	t.Run("stale previous hash cannot replace password or revoke session", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := t.Context()
		require.NoError(t, s.CreateSession(ctx, "local-session", accounts.User{Name: "admin", Local: true}, time.Now().Add(time.Hour)))
		require.ErrorIs(t, s.ChangePassword(ctx, "admin", "stale-hash", "new-hash"), accounts.ErrNotFound)
		hash, err := s.LookupCredential(ctx, "admin")
		require.NoError(t, err)
		assert.Equal(t, "hash", hash)
		_, err = s.LookupSession(ctx, "local-session")
		require.NoError(t, err)
	})

	t.Run("password replacement revokes only own local sessions", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := t.Context()
		require.NoError(t, s.CreateLocalUser(ctx, "alice", "alice-hash"))
		link := accounts.IdentityLink{
			Username: "admin",
			Issuer:   "issuer",
			Subject:  "subject",
		}
		// Register the verified subject before linking it to the administrator.
		_, err := s.ResolveExternalAccount(ctx, link, "fallback", false)
		require.ErrorIs(t, err, accounts.ErrNotFound)
		require.NoError(t, s.ApproveIdentity(ctx, link))
		expires := time.Now().Add(time.Hour)
		require.NoError(t, s.CreateSession(ctx, "admin-local", accounts.User{Name: "admin", Local: true}, expires))
		require.NoError(t, s.CreateSession(ctx, "alice-local", accounts.User{Name: "alice", Local: true}, expires))
		require.NoError(t, s.CreateSession(ctx, "admin-external", accounts.User{
			Name:    "admin",
			Issuer:  link.Issuer,
			Subject: link.Subject,
		}, expires))
		require.NoError(t, s.ChangePassword(ctx, "admin", "hash", "new-hash"))
		hash, err := s.LookupCredential(ctx, "admin")
		require.NoError(t, err)
		assert.Equal(t, "new-hash", hash)
		_, err = s.LookupSession(ctx, "admin-local")
		require.ErrorIs(t, err, accounts.ErrNotFound)
		_, err = s.LookupSession(ctx, "alice-local")
		require.NoError(t, err)
		_, err = s.LookupSession(ctx, "admin-external")
		require.NoError(t, err)
	})
}
