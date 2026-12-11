package accounts

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
)

// externalUsernameDigestBytes sets the truncated digest length in generated external usernames.
const externalUsernameDigestBytes = 16

// externalUsername provides a stable alternative for invalid or already-used names.
func externalUsername(issuer, subject string) string {
	digest := sha256.Sum256(fmt.Appendf(nil, "%d:%s%s", len(issuer), issuer, subject))
	return fmt.Sprintf("external-%x", digest[:externalUsernameDigestBytes])
}

// ApproveExternalAccount creates a user without a local password.
func (s *Service) ApproveExternalAccount(ctx context.Context, actor User, name, subject string) error {
	if err := s.RequireAdministrator(ctx, actor); err != nil {
		return err
	}

	name = strings.TrimSpace(name)
	if !s.canUpdateIdentity(actor, subject) || !ValidUsername(name) {
		return ErrInvalidLocalInput
	}

	return accountOperationError(s.repository.ApproveExternalAccount(ctx, IdentityLink{
		Username: name,
		Issuer:   s.issuer,
		Subject:  subject,
	}))
}

// IdentityLinks lists explicit mappings for the authenticated administration page.
func (s *Service) IdentityLinks(ctx context.Context) ([]IdentityLink, error) {
	if s.issuer == "" {
		return nil, nil
	}

	return s.repository.IdentityLinks(ctx, s.issuer)
}

// PendingIdentities lists verified login attempts awaiting approval for the active issuer.
func (s *Service) PendingIdentities(ctx context.Context) ([]string, error) {
	if s.issuer == "" {
		return nil, nil
	}

	return s.repository.PendingIdentities(ctx, s.issuer)
}

// UpdateIdentity assigns or removes an external login from a local account.
func (s *Service) UpdateIdentity(ctx context.Context, actor User, name, subject string, add bool) error {
	if err := s.RequireAdministrator(ctx, actor); err != nil {
		return err
	}
	if !s.canUpdateIdentity(actor, subject) {
		return ErrInvalidLocalInput
	}

	link := IdentityLink{
		Username: name,
		Issuer:   s.issuer,
		Subject:  subject,
	}
	if add {
		return accountOperationError(s.repository.ApproveIdentity(ctx, link))
	}
	if actor.Issuer == s.issuer && actor.Subject == subject {
		return ErrAccountUnavailable
	}

	return accountOperationError(s.repository.UnlinkIdentity(ctx, link))
}

// canUpdateIdentity requires an authenticated account and a provider-scoped subject.
func (s *Service) canUpdateIdentity(actor User, subject string) bool {
	return actor.Name != "" && s.issuer != "" && strings.TrimSpace(subject) != ""
}

// ResolveExternal binds a verified subject without adopting an existing account by username.
func (s *Service) ResolveExternal(ctx context.Context, link IdentityLink, registration bool) (User, error) {
	fallback := externalUsername(link.Issuer, link.Subject)

	link.Username = strings.TrimSpace(link.Username)

	if !ValidUsername(link.Username) {
		link.Username = fallback
	}

	name, err := s.repository.ResolveExternalAccount(ctx, link, fallback, registration)
	if err != nil {
		return User{}, err
	}

	return User{
		Name:    name,
		Issuer:  link.Issuer,
		Subject: link.Subject,
	}, nil
}
