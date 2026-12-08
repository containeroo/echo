package auth

import (
	"context"
	"crypto/sha256"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/appkit/auth/browser"
	"github.com/containeroo/appkit/auth/local"
	"github.com/containeroo/appkit/auth/oidc"
	"github.com/containeroo/appkit/auth/proxy"
	"github.com/containeroo/appkit/auth/session"

	"github.com/containeroo/echo/internal/accounts"
)

// Service owns the selected authentication mode and its application-specific policy.
type Service struct {
	// Accounts owns directory and password administration independently of HTTP.
	Accounts *accounts.Service
	// logger records authentication outcomes without exposing credentials.
	logger *slog.Logger
	// mode is the configured browser authentication method.
	mode appkitauth.Mode
	// routePrefix scopes OIDC redirects to the application.
	routePrefix string
	// authorization is the shared external identity access policy.
	authorization externalAuthorization
	// registration allows eligible unknown external identities to create accounts.
	registration bool
	// repository owns persisted administrator credentials and session hashes.
	repository Repository
	// setupRequired caches the persisted bootstrap state until first setup commits.
	setupRequired atomic.Bool
	// setupDigest authenticates first-run setup without retaining the plain-text token.
	setupDigest [sha256.Size]byte
	// sessions issues and verifies Appkit opaque browser sessions.
	sessions session.Manager[User]
	// cookies configures the HTTP-only, path-scoped browser session cookie.
	cookies session.CookieConfig
	// local verifies the local administrator's stored credentials.
	local local.Service[User]
	// recovery permits local sessions alongside the configured external provider.
	recovery bool
	// issuer scopes identity links to the configured OIDC provider or proxy.
	issuer string
	// proxy authenticates identities asserted by a trusted ingress.
	proxy *proxy.Authenticator[User]
	// oidcMu serializes discovery and caches the first successful flow.
	oidcMu sync.Mutex
	// discoverOIDC initializes the configured external provider on demand.
	discoverOIDC func(context.Context) (*oidc.Flow, error)
	// oidc performs the verified OIDC authorization-code flow.
	oidc *oidc.Flow
}

// Mode reports the selected authentication method.
func (s *Service) Mode() appkitauth.Mode {
	return s.mode
}

// Authenticate validates the trusted proxy or an Appkit server-side browser session.
func (s *Service) Authenticate(r *http.Request) (User, error) {
	provider := browser.Authenticator[User]{
		Policy:  s.policy(),
		Session: s.sessionOrigin,
	}
	if s.proxy != nil {
		provider.Primary = appkitauth.AuthenticatorFunc[User](s.authenticateProxy)
	}

	user, err := provider.Authenticate(r)
	if err != nil {
		return User{}, err
	}
	user.Profile, err = s.repository.AccountProfile(r.Context(), user.Name)
	if errors.Is(err, accounts.ErrNotFound) {
		return User{}, appkitauth.ErrUnauthenticated
	}
	if err != nil {
		return User{}, err
	}
	return user, nil
}

// policy returns the effective deployment authentication settings.
func (s *Service) policy() browser.Policy {
	return browser.Policy{
		Mode:     s.mode,
		Issuer:   s.issuer,
		Recovery: s.recovery,
	}
}

// sessionOrigin reads the account and sign-in method persisted with its session.
func (s *Service) sessionOrigin(r *http.Request) (User, browser.Origin, error) {
	auth := session.Authenticator[User]{
		Manager:    s.sessions,
		CookieName: cookieName,
	}

	user, err := auth.Authenticate(r)
	origin := browser.Origin{
		Mode:   appkitauth.ModeOIDC,
		Issuer: user.Issuer,
	}

	if user.Local {
		origin = browser.Origin{Mode: appkitauth.ModeLocal}
	}

	return user, origin, err
}

// LocalLoginEnabled reports whether password authentication is available.
func (s *Service) LocalLoginEnabled() bool { return s.policy().LocalEnabled() }

// RegistrationEnabled reports whether automatic external account provisioning is enabled.
func (s *Service) RegistrationEnabled() bool {
	return s.mode != appkitauth.ModeLocal && s.registration
}

// SetupRequired reports the startup-loaded setup state without querying PostgreSQL.
func (s *Service) SetupRequired() bool {
	return s.setupRequired.Load()
}

// Verify that Service implements Appkit request authentication.
var _ appkitauth.Authenticator[User] = (*Service)(nil)

// RefreshSetup observes initial setup completed on another replica and caches its final state.
func (s *Service) RefreshSetup(ctx context.Context) error {
	if !s.SetupRequired() {
		return nil
	}

	required, err := s.repository.SetupRequired(ctx)
	if err == nil && !required {
		s.setupRequired.Store(false)
	}

	return err
}
