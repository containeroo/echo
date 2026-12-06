package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/appkit/auth/local"
	"github.com/containeroo/appkit/auth/session"

	"github.com/containeroo/echo/internal/accounts"
)

// localCredentials fetches the administrator's persisted bcrypt hash.
type localCredentials struct {
	// repository reads local account credentials.
	repository Repository
}

// LookupCredential implements Appkit's local credential-store contract.
func (s localCredentials) LookupCredential(ctx context.Context, username string) (user User, hash string, err error) {
	hash, err = s.repository.LookupCredential(ctx, username)
	if errors.Is(err, accounts.ErrNotFound) {
		return User{}, "", appkitauth.ErrInvalidCredentials
	}
	if err != nil {
		return User{}, "", err
	}

	return User{
		Name:  username,
		Local: true,
	}, hash, nil
}

// newLocal connects Appkit's local credential verifier to persisted credentials.
func newLocal(repository Repository, manager session.Manager[User]) local.Service[User] {
	return local.Service[User]{
		Credentials: localCredentials{repository: repository},
		Sessions:    manager,
	}
}

// SetupLocal atomically provisions the initial administrator and issues a session in local mode.
func (s *Service) SetupLocal(w http.ResponseWriter, r *http.Request, token, username, password string) error {
	if !s.SetupRequired() {
		return accounts.ErrSetupComplete
	}

	username = strings.TrimSpace(username)

	setup := local.Setup[User]{
		TokenDigest: &s.setupDigest, Validate: accounts.ValidateCredentials,
		Create: func(ctx context.Context, name, hash string) (User, error) {
			return User{
				Name:  name,
				Local: true,
			}, s.repository.CreateInitialAdministrator(ctx, name, hash)
		},
	}

	user, err := setup.Bootstrap(r.Context(), token, username, password)
	if errors.Is(err, accounts.ErrSetupComplete) {
		// Another concurrent setup already committed the initial administrator.
		s.setupRequired.Store(false)
	}

	if err != nil {
		switch {
		case errors.Is(err, appkitauth.ErrForbidden):
			s.logger.DebugContext(r.Context(), "initial setup rejected",
				"event", "initial_setup_rejected",
				"reason", "invalid_setup_authorization",
			)
		case errors.Is(err, accounts.ErrInvalidLocalInput):
			s.logger.DebugContext(r.Context(), "initial setup rejected",
				"event", "initial_setup_rejected",
				"reason", "invalid_local_input",
			)
		}

		return err
	}

	// Disable setup as soon as the database commit succeeds, even if the
	// subsequent session creation fails.
	s.setupRequired.Store(false)

	s.logger.InfoContext(r.Context(), "initial administrator created",
		"event", "initial_setup_completed",
	)

	// External deployments must explicitly choose provider sign-in or local recovery.
	if s.mode != appkitauth.ModeLocal {
		return nil
	}
	// A setup commit cannot be rolled back if issuing a session fails; normal login remains available.
	sessionToken, err := s.sessions.Start(r.Context(), user)
	if err != nil {
		return err
	}

	http.SetCookie(w, s.cookies.Cookie(sessionToken, false))

	return nil
}

// SignInLocal verifies persisted bcrypt credentials and issues a browser session.
func (s *Service) SignInLocal(w http.ResponseWriter, r *http.Request, username, password string) error {
	if !s.LocalLoginEnabled() {
		s.logger.DebugContext(r.Context(), "local sign-in rejected",
			"event", "local_authentication_rejected",
			"reason", "local_login_disabled",
		)

		return appkitauth.ErrForbidden
	}

	_, sessionToken, err := s.local.SignIn(r.Context(), username, password)
	if err != nil {
		if errors.Is(err, appkitauth.ErrInvalidCredentials) || errors.Is(err, appkitauth.ErrForbidden) {
			s.logger.DebugContext(r.Context(), "local sign-in rejected",
				"event", "local_authentication_rejected",
				"reason", "credentials_rejected",
			)
		}

		return err
	}

	http.SetCookie(w, s.cookies.Cookie(sessionToken, false))

	return nil
}
