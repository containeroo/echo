package auth

import (
	"context"
	"errors"
	"fmt"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/appkit/auth/provisioning"

	"github.com/containeroo/echo/internal/accounts"
)

// ErrExternalAccountUnavailable indicates that a verified identity has no enabled account.
// It retains the forbidden classification for callers that handle all denials alike.
var ErrExternalAccountUnavailable = fmt.Errorf("external account unavailable: %w", appkitauth.ErrForbidden)

// resolveExternal binds the verified subject to an enabled local account.
func (s *Service) resolveExternal(ctx context.Context, identity appkitauth.ExternalIdentity) (User, error) {
	if s.SetupRequired() {
		return User{}, appkitauth.ErrUnauthenticated
	}

	resolver := provisioning.Accounts[User]{
		Resolve: s.lookupAccount,
		IsAdministrator: func(u User) bool {
			allowed, err := s.repository.IsAdministrator(ctx, u.Name)
			return err == nil && allowed
		},
	}

	return resolver.Login(
		ctx,
		provisioning.AccessPolicy{
			RequireAdministrator: false,
			AllowRegistration:    s.RegistrationEnabled(),
		},
		provisioning.Identity{
			Issuer:      identity.Issuer,
			Subject:     identity.Subject,
			Username:    identity.Username,
			Email:       identity.Email,
			DisplayName: identity.DisplayName,
		})
}

// lookupAccount resolves a verified subject without adopting accounts by name.
func (s *Service) lookupAccount(ctx context.Context, id provisioning.Identity, registration bool) (User, error) {
	user, err := s.Accounts.ResolveExternal(ctx, accounts.IdentityLink{
		Issuer:   id.Issuer,
		Subject:  id.Subject,
		Username: id.Username,
	}, registration)
	if errors.Is(err, accounts.ErrNotFound) {
		s.logger.DebugContext(ctx, "external authorization rejected",
			"event", "external_authorization_rejected",
			"reason", "no_enabled_account_mapping",
		)

		return User{}, ErrExternalAccountUnavailable
	}
	if err != nil {
		return User{}, err
	}

	if err := s.Accounts.SyncExternalProfile(ctx, user, id.Email, id.DisplayName); err != nil {
		if errors.Is(err, accounts.ErrNotFound) {
			return User{}, appkitauth.ErrForbidden
		}
		return User{}, err
	}

	return user, nil
}
