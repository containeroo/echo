package auth

import (
	"errors"
	"net/http"

	"github.com/containeroo/appkit/auth/proxy"
)

// proxyIssuer namespaces trusted-proxy subjects.
const proxyIssuer = "echo-proxy"

// newTrustedProxy validates trusted peers and resolves externally verified accounts.
func newTrustedProxy(cfg proxy.Config, resolve proxy.Resolver[User]) (*proxy.Authenticator[User], error) {
	authenticator, err := proxy.New(cfg, proxyIssuer, resolve)
	if err != nil {
		return nil, err
	}

	return &authenticator, nil
}

// authenticateProxy logs why Appkit could not extract a trusted identity.
func (s *Service) authenticateProxy(r *http.Request) (User, error) {
	user, err := s.proxy.Authenticate(r)
	var reason string
	switch {
	case errors.Is(err, proxy.ErrUntrustedProxy):
		reason = "untrusted_proxy"
	case errors.Is(err, proxy.ErrMissingSubject):
		reason = "missing_subject_header"
	case errors.Is(err, proxy.ErrMissingIdentity):
		reason = "missing_identity_headers"
	default:
		// The request middleware owns unexpected authentication errors.
		return user, err
	}

	s.logger.DebugContext(r.Context(), "trusted proxy authentication rejected",
		"event", "proxy_authentication_rejected",
		"reason", reason,
		"subject_headers", s.proxy.SubjectHeaders,
		"username_headers", s.proxy.UsernameHeaders,
		"email_headers", s.proxy.EmailHeaders,
	)

	return user, err
}
