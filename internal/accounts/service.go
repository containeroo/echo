package accounts

import (
	"context"

	appkitauth "github.com/containeroo/appkit/auth"
)

// Repository is the persistence contract required by account administration.
type Repository interface {
	// AccountProfile loads the current profile of an enabled account.
	AccountProfile(context.Context, string) (Profile, error)
	// SyncExternalProfile records provider metadata for an existing identity link.
	SyncExternalProfile(context.Context, IdentityLink, string, string) error
	// SaveDisplayNameOverride updates only the account presentation preference.
	SaveDisplayNameOverride(context.Context, string, string) error
	IsAdministrator(context.Context, string) (bool, error)
	SetAdministrator(context.Context, string, string, bool) error
	LookupCredential(context.Context, string) (string, error)
	ChangePassword(context.Context, string, string, string) error
	LocalUsers(context.Context) ([]LocalUser, error)
	CreateLocalUser(context.Context, string, string) error
	SetLocalAccess(context.Context, string, string, bool) error
	ApproveExternalAccount(context.Context, IdentityLink) error
	IdentityLinks(context.Context, string) ([]IdentityLink, error)
	PendingIdentities(context.Context, string) ([]string, error)
	ApproveIdentity(context.Context, IdentityLink) error
	UnlinkIdentity(context.Context, IdentityLink) error
	ResolveExternalAccount(context.Context, IdentityLink, string, bool) (string, error)
}

// Service applies account policies independently of browser transport and storage.
type Service struct {
	// repository persists directory changes atomically.
	repository Repository
	// localLogin enables password management for this deployment.
	localLogin bool
	// issuer scopes administration to the active external provider.
	issuer string
}

// New configures account administration using the finalized authentication policy.
func New(repository Repository, localLogin bool, issuer string) *Service {
	return &Service{
		repository: repository,
		localLogin: localLogin,
		issuer:     issuer,
	}
}

// RequireAdministrator checks the current persisted instance role.
func (s *Service) RequireAdministrator(ctx context.Context, actor User) error {
	allowed, err := s.repository.IsAdministrator(ctx, actor.Name)
	if err != nil {
		return err
	}

	if !allowed {
		return appkitauth.ErrForbidden
	}

	return nil
}

// SetAdministrator grants or revokes instance administration without changing group memberships.
func (s *Service) SetAdministrator(ctx context.Context, actor User, name string, enabled bool) error {
	if err := s.RequireAdministrator(ctx, actor); err != nil {
		return err
	}

	return accountOperationError(s.repository.SetAdministrator(ctx, actor.Name, name, enabled))
}
