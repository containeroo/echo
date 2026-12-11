package accounts

import (
	"context"
	"testing"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// identityAccountFixture records account resolution and external identity changes.
type identityAccountFixture struct {
	// accountRepoFixture provides the common account repository behavior.
	accountRepoFixture
	// link captures the external identity being linked or resolved.
	link IdentityLink
	// fallback records the fallback external account name.
	fallback string
	// registration records whether the caller allowed account creation.
	registration bool
}

// ApproveIdentity captures the identity link submitted for approval.
func (f *identityAccountFixture) ApproveIdentity(_ context.Context, link IdentityLink) error {
	f.link = link
	return nil
}

// UnlinkIdentity captures the identity link selected for removal.
func (f *identityAccountFixture) UnlinkIdentity(_ context.Context, link IdentityLink) error {
	f.link = link
	return nil
}

// ResolveExternalAccount captures the identity and registration policy used for resolution.
func (f *identityAccountFixture) ResolveExternalAccount(_ context.Context, link IdentityLink, fallback string, registration bool) (string, error) {
	f.link, f.fallback, f.registration = link, fallback, registration
	return "resolved", nil
}

func TestUpdateIdentity(t *testing.T) {
	t.Parallel()

	t.Run("denied actor cannot link identity", func(t *testing.T) {
		t.Parallel()

		repo := &identityAccountFixture{}
		require.ErrorIs(t, New(repo, true, "issuer").UpdateIdentity(t.Context(), User{Name: "alice"}, "bob", "subject", true), appkitauth.ErrForbidden)
		assert.Empty(t, repo.link)
	})

	t.Run("cannot unlink own active external identity", func(t *testing.T) {
		t.Parallel()

		repo := &identityAccountFixture{admin: true}
		actor := User{
			Name:    "alice",
			Issuer:  "issuer",
			Subject: "subject",
		}
		require.ErrorIs(t, New(repo, true, "issuer").UpdateIdentity(t.Context(), actor, "alice", "subject", false), ErrAccountUnavailable)
		assert.Empty(t, repo.link)
	})

	t.Run("links opaque subject in active issuer", func(t *testing.T) {
		t.Parallel()

		repo := &identityAccountFixture{admin: true}
		require.NoError(t, New(repo, true, "issuer").UpdateIdentity(t.Context(), User{Name: "alice"}, "bob", " subject ", true))
		assert.Equal(t, IdentityLink{
			Username: "bob",
			Issuer:   "issuer",
			Subject:  " subject ",
		}, repo.link)
	})

	t.Run("missing active issuer rejects mutation", func(t *testing.T) {
		t.Parallel()

		repo := &identityAccountFixture{admin: true}
		require.ErrorIs(t, New(repo, true, "").UpdateIdentity(t.Context(), User{Name: "alice"}, "bob", "subject", true), ErrInvalidLocalInput)
		assert.Empty(t, repo.link)
	})
}

func TestResolveExternal(t *testing.T) {
	t.Parallel()

	t.Run("invalid username receives stable provider scoped fallback", func(t *testing.T) {
		t.Parallel()

		repo := &identityAccountFixture{}
		link := IdentityLink{
			Issuer:   "issuer",
			Subject:  " subject ",
			Username: "bad\x00name",
		}
		user, err := New(repo, true, "issuer").ResolveExternal(t.Context(), link, false)
		require.NoError(t, err)
		assert.Equal(t, repo.fallback, repo.link.Username)
		assert.True(t, ValidUsername(repo.fallback))
		assert.Equal(t, externalUsername(link.Issuer, link.Subject), repo.fallback)
		assert.NotEqual(t, externalUsername("other", link.Subject), repo.fallback)
		assert.False(t, repo.registration)
		assert.Equal(t, User{
			Name:    "resolved",
			Issuer:  "issuer",
			Subject: " subject ",
		}, user)
	})
}
