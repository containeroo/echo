package auth

import (
	"testing"

	"github.com/containeroo/echo/internal/accounts"
	"github.com/containeroo/echo/internal/postgres"
	"github.com/stretchr/testify/require"
)

// linkTestIdentity exercises pending sign-in and explicit approval to establish an account mapping.
func linkTestIdentity(t *testing.T, store *postgres.Store, link accounts.IdentityLink) {
	t.Helper()

	_, err := store.ResolveExternalAccount(t.Context(), link, "fallback", false)
	require.ErrorIs(t, err, accounts.ErrNotFound)
	require.NoError(t, store.ApproveIdentity(t.Context(), link))
}
