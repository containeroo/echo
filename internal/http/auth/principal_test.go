package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/echo/internal/apitoken"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// principalTokenFixture records the digest used to authenticate an API principal.
type principalTokenFixture struct {
	// Repository supplies the operations outside this fixture.
	apitoken.Repository
	// digest captures the token digest sent for authentication.
	digest []byte
	// principal determines the identity returned by token authentication.
	principal apitoken.Principal
	// err carries the operation's error for assertions.
	err error
}

// AuthenticateToken supplies the authentication result for the presented digest.
func (f *principalTokenFixture) AuthenticateToken(_ context.Context, digest []byte) (apitoken.Principal, error) {
	f.digest = digest
	return f.principal, f.err
}

func TestBearerAuthenticator(t *testing.T) {
	t.Parallel()

	t.Run("absent credential allows browser fallback", func(t *testing.T) {
		t.Parallel()

		_, err := (BearerAuthenticator{}).Authenticate(httptest.NewRequest(http.MethodGet, "/", nil))
		require.ErrorIs(t, err, appkitauth.ErrUnauthenticated)
	})

	t.Run("malformed explicit credential is rejected", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Authorization", "Bearer invalid")
		_, err := (BearerAuthenticator{}).Authenticate(r)
		require.ErrorIs(t, err, apitoken.ErrCredentials)
	})

	t.Run("valid token passes only its digest", func(t *testing.T) {
		t.Parallel()

		token, digest, err := apitoken.Generate()
		require.NoError(t, err)
		repo := &principalTokenFixture{principal: apitoken.Principal{
			TokenID:  "token-id",
			Kind:     apitoken.Group,
			GroupID:  "group-id",
			ReadOnly: true,
		}}
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		principal, err := (BearerAuthenticator{Tokens: repo}).Authenticate(r)
		require.NoError(t, err)
		assert.Equal(t, digest, repo.digest)
		assert.Equal(t, repo.principal, principal)
	})

	t.Run("missing store fails closed", func(t *testing.T) {
		t.Parallel()

		token, _, err := apitoken.Generate()
		require.NoError(t, err)
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		_, err = (BearerAuthenticator{}).Authenticate(r)
		require.ErrorContains(t, err, "store unavailable")
	})

	t.Run("repository failure is not treated as missing credentials", func(t *testing.T) {
		t.Parallel()

		token, _, err := apitoken.Generate()
		require.NoError(t, err)
		failure := errors.New("database unavailable")
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		_, err = (BearerAuthenticator{Tokens: &principalTokenFixture{err: failure}}).Authenticate(r)
		require.ErrorIs(t, err, failure)
	})
}

func TestBrowserPrincipal(t *testing.T) {
	t.Parallel()

	provider := appkitauth.AuthenticatorFunc[User](func(*http.Request) (User, error) { return User{Name: "alice", Local: true}, nil })
	principal, err := (BrowserPrincipal{Identity: provider}).Authenticate(httptest.NewRequest(http.MethodGet, "/", nil))
	require.NoError(t, err)
	assert.Equal(t, apitoken.Principal{Username: "alice"}, principal)
}
