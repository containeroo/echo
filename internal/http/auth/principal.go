package auth

import (
	"errors"
	"net/http"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/echo/internal/apitoken"
)

// PrincipalAuthenticator resolves a user or machine identity.
type PrincipalAuthenticator interface {
	Authenticate(*http.Request) (apitoken.Principal, error)
}

// BearerAuthenticator resolves only explicitly supplied API credentials.
type BearerAuthenticator struct {
	// Tokens validates opaque credentials against persistent token state.
	Tokens apitoken.Repository
}

// Authenticate distinguishes absent credentials from rejected credentials.
func (a BearerAuthenticator) Authenticate(r *http.Request) (apitoken.Principal, error) {
	headers := r.Header.Values("Authorization")
	if len(headers) == 0 {
		return apitoken.Principal{}, appkitauth.ErrUnauthenticated
	}
	digest, err := apitoken.DigestBearer(headers)
	if err != nil {
		return apitoken.Principal{}, err
	}
	if a.Tokens == nil {
		return apitoken.Principal{}, errors.New("API token store unavailable")
	}
	return a.Tokens.AuthenticateToken(r.Context(), digest)
}

// BrowserPrincipal adapts the existing browser authentication service without changing its policy.
type BrowserPrincipal struct {
	// Identity authenticates the current browser account.
	Identity appkitauth.Authenticator[User]
}

// Authenticate converts a verified browser account into a request principal.
func (a BrowserPrincipal) Authenticate(r *http.Request) (apitoken.Principal, error) {
	u, err := a.Identity.Authenticate(r)
	return apitoken.Principal{Username: u.Name}, err
}
