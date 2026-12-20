package auth

import (
	"context"
	"errors"
	"net/http"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/appkit/auth/oidc"
	appkitconfig "github.com/containeroo/appkit/config"
)

// oidcStateCookieName isolates the signed OIDC authorization state cookie.
const oidcStateCookieName = "echo_oidc_state"

// newOIDC configures the verified authorization-code flow with Appkit's state and PKCE handling.
func newOIDC(ctx context.Context, cfg appkitconfig.OIDC, publicURL, routePrefix string) (*oidc.Flow, error) {
	return oidc.New(ctx, oidc.Config{
		Issuer:       cfg.Issuer,
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret.Reveal(),
		StateSecret:  cfg.SessionSecret.Reveal(),
		CallbackURL:  publicURL + "/auth/callback",
		CookieName:   oidcStateCookieName,
		CookiePath:   cookiePath(routePrefix),
		GroupClaim:   cfg.GroupClaim,
	})
}

// oidcFlow discovers the provider on first use and retries discovery after an outage.
func (s *Service) oidcFlow(ctx context.Context) (*oidc.Flow, error) {
	if s.discoverOIDC == nil {
		return nil, appkitauth.ErrForbidden
	}

	s.oidcMu.Lock()
	defer s.oidcMu.Unlock()

	if s.oidc != nil {
		return s.oidc, nil
	}

	flow, err := s.discoverOIDC(ctx)
	if err == nil {
		s.oidc = flow
	}

	return flow, err
}

// BeginOIDC redirects with signed state and PKCE and logs public login failures.
func (s *Service) BeginOIDC(w http.ResponseWriter, r *http.Request) error {
	flow, err := s.oidcFlow(r.Context())
	if err != nil {
		s.logOIDCDiscoveryError(r.Context(), err)
		return err
	}

	err = flow.Begin(w, r, s.routePrefix+"/")
	if err != nil {
		s.logger.ErrorContext(r.Context(), "OIDC login unavailable",
			"event", "oidc_authentication_failed",
			"reason", "authorization_start_failed",
		)
	}

	return err
}

// CompleteOIDC authorizes the OIDC principal, creates a session, and logs callback failures.
func (s *Service) CompleteOIDC(w http.ResponseWriter, r *http.Request) error {
	flow, err := s.oidcFlow(r.Context())
	if err != nil {
		s.logOIDCDiscoveryError(r.Context(), err)
		return err
	}

	identity, _, err := flow.Complete(w, r)
	if err != nil {
		s.logOIDCCallbackError(r.Context(), err)
		return err
	}

	user, err := s.authorizeExternal(r.Context(), identity)
	if err != nil {
		s.logOIDCAuthorizationError(r.Context(), err)
		return err
	}

	token, err := s.sessions.Start(r.Context(), user)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "OIDC session creation failed",
			"event", "oidc_authentication_failed",
			"reason", "session_creation_failed",
		)
		return err
	}

	http.SetCookie(w, s.cookies.Cookie(token, false))

	return nil
}

// logOIDCDiscoveryError logs operational discovery failures without logging provider details.
func (s *Service) logOIDCDiscoveryError(ctx context.Context, err error) {
	if errors.Is(err, appkitauth.ErrForbidden) {
		return
	}
	s.logger.ErrorContext(ctx, "OIDC login unavailable",
		"event", "oidc_authentication_failed",
		"reason", "provider_discovery_failed",
	)
}

// logOIDCCallbackError logs only the callback stage because provider errors can contain credentials.
func (s *Service) logOIDCCallbackError(ctx context.Context, err error) {
	if errors.Is(err, appkitauth.ErrInvalidCredentials) {
		s.logger.DebugContext(ctx, "OIDC callback rejected",
			"event", "oidc_authentication_failed",
			"reason", "callback_verification_failed",
		)
		return
	}
	s.logger.ErrorContext(ctx, "OIDC callback failed",
		"event", "oidc_authentication_failed",
		"reason", "callback_verification_failed",
	)
}

// logOIDCAuthorizationError logs operational failures; shared authorization already logs denials.
func (s *Service) logOIDCAuthorizationError(ctx context.Context, err error) {
	if errors.Is(err, appkitauth.ErrForbidden) {
		return
	}
	s.logger.ErrorContext(ctx, "external account resolution failed",
		"event", "external_authorization_failed",
		"reason", "account_resolution_failed",
	)
}
