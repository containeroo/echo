package auth

import (
	"context"
	"errors"
	"strings"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/appkit/auth/groups"
)

// externalAuthorization defines the application-owned group gate for external login.
type externalAuthorization struct {
	// groups lists eligible external login groups; empty disables the group gate.
	groups []string
}

// newExternalAuthorization validates and copies the external authorization policy.
func newExternalAuthorization(cfg Config) (externalAuthorization, error) {
	if !cfg.Mode.External() {
		return externalAuthorization{}, nil
	}

	policy := externalAuthorization{}
	for _, group := range cfg.AllowedGroups {
		group = strings.TrimSpace(group)
		if group == "" {
			return externalAuthorization{}, errors.New("allowed-groups must not contain blank groups")
		}
		policy.groups = append(policy.groups, group)
	}

	if len(policy.groups) == 0 {
		return policy, nil
	}
	if cfg.Mode == appkitauth.ModeProxy && len(cfg.Proxy.GroupHeaders) == 0 {
		return externalAuthorization{}, errors.New("allowed-groups requires trusted-group-headers in proxy mode")
	}
	if cfg.Mode == appkitauth.ModeOIDC && strings.TrimSpace(cfg.OIDC.GroupClaim) == "" {
		return externalAuthorization{}, errors.New("allowed-groups requires oidc-group-claim in OIDC mode")
	}

	return policy, nil
}

// permits reports whether a verified external identity passes the group gate.
func (p externalAuthorization) permits(identity appkitauth.ExternalIdentity) bool {
	return len(p.groups) == 0 || groups.ContainsAny(identity.Groups, p.groups...)
}

// authorizeExternal checks optional group membership before resolving or provisioning an account.
func (s *Service) authorizeExternal(ctx context.Context, identity appkitauth.ExternalIdentity) (User, error) {
	if !s.authorization.permits(identity) {
		reason := "group_mismatch"
		if len(identity.Groups) == 0 {
			reason = "missing_groups"
		}

		s.logger.DebugContext(ctx, "external authorization rejected",
			"event", "external_authorization_rejected",
			"reason", reason,
			"required_groups", s.authorization.groups,
			"received_group_count", len(identity.Groups),
		)

		return User{}, appkitauth.ErrForbidden
	}

	// The caller owns operational failures; this shared policy logs only rejections.
	return s.resolveExternal(ctx, identity)
}
