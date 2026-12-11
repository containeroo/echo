package middleware

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/http/auth"
	"github.com/containeroo/echo/internal/http/response"
	"github.com/containeroo/echo/internal/security"
)

// AuthenticateAPI tries bearer credentials first, falling back only when absent.
func AuthenticateAPI(logger *slog.Logger, publicURL string, authenticators ...auth.PrincipalAuthenticator) func(http.Handler) http.Handler {
	expected, _ := url.Parse(publicURL)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, err := authenticatePrincipal(r, authenticators)
			if err != nil {
				handleAuthenticationError(w, r, logger, err)
				return
			}
			if !authorizeAPIRequest(w, r, p, expected) {
				return
			}

			if p.TokenID != "" {
				logger.DebugContext(r.Context(), "API authenticated",
					"event", "api_authenticated",
					"token_id", p.TokenID,
					"owner_type", p.Kind,
					"username", p.Username,
					"group_id", p.GroupID,
				)
			}

			next.ServeHTTP(w, r.WithContext(apitoken.WithPrincipal(r.Context(), p)))
		})
	}
}

// authenticatePrincipal advances to another authenticator only when credentials are absent.
func authenticatePrincipal(r *http.Request, authenticators []auth.PrincipalAuthenticator) (apitoken.Principal, error) {
	for _, authenticator := range authenticators {
		p, err := authenticator.Authenticate(r)
		if !errors.Is(err, appkitauth.ErrUnauthenticated) {
			return p, err
		}
	}
	return apitoken.Principal{}, appkitauth.ErrUnauthenticated
}

// authorizeAPIRequest enforces origin and read-only restrictions on authenticated requests.
func authorizeAPIRequest(w http.ResponseWriter, r *http.Request, p apitoken.Principal, expected *url.URL) bool {
	if isCrossOriginBrowserWrite(p, r, expected) {
		response.Problem(w, http.StatusForbidden, "Cross-origin request denied.", nil)
		return false
	}
	if p.ReadOnly && !isReadOnlyMethod(r.Method) {
		response.Problem(w, http.StatusForbidden, "Token is read only.", nil)
		return false
	}
	return true
}

// handleAuthenticationError maps authentication failures to safe API responses.
func handleAuthenticationError(w http.ResponseWriter, r *http.Request, logger *slog.Logger, err error) {
	switch {
	case errors.Is(err, appkitauth.ErrUnauthenticated), errors.Is(err, apitoken.ErrCredentials), errors.Is(err, appkitauth.ErrInvalidCredentials):
		apiUnauthorized(w)
	case errors.Is(err, appkitauth.ErrForbidden):
		response.Problem(w, http.StatusForbidden, "Account access denied.", nil)
	default:
		logger.ErrorContext(r.Context(), "API authentication unavailable",
			"event", "api_authentication_failed",
			"route", r.Pattern,
			"error_kind", security.ErrorKind(err),
		)
		response.Problem(w, http.StatusInternalServerError, "Authentication unavailable.", nil)
	}
}

// apiUnauthorized returns a protocol-specific challenge without credential details.
func apiUnauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="Echo"`)
	response.Problem(w, http.StatusUnauthorized, "Authentication credentials are required or invalid.", nil)
}

// RequireGroupAPI resolves an authorized group identifier and attaches its canonical UUID.
func RequireGroupAPI(repo group.Repository, required group.Role) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := apitoken.FromContext(r.Context())
			if repo == nil {
				response.Problem(w, http.StatusServiceUnavailable, "Authorization unavailable.", nil)
				return
			}
			selected, err := repo.GroupByPath(r.Context(), p.Username, r.PathValue("group"))
			if errors.Is(err, group.ErrNotFound) {
				err = group.ErrForbidden
			}
			if !apiPermission(w, err, selected.Role.Allows(required)) {
				return
			}
			ctx := group.WithScope(r.Context(), group.Scope{
				Actor:     p.Username,
				GroupID:   selected.ID,
				GroupSlug: selected.Slug,
			})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequireInstanceAPI checks instance privileges without treating personal tokens as administrators.
func RequireInstanceAPI(repo group.Authorizer) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := apitoken.FromContext(r.Context())
			if p.TokenID != "" && p.Kind != apitoken.Instance {
				response.Problem(w, http.StatusForbidden, "Instance access denied.", nil)
				return
			}
			if repo == nil {
				response.Problem(w, http.StatusServiceUnavailable, "Authorization unavailable.", nil)
				return
			}
			allowed, err := repo.IsAdministrator(r.Context(), p.Username)
			if !apiPermission(w, err, allowed) {
				return
			}
			next.ServeHTTP(w, r.WithContext(group.WithScope(r.Context(), group.Scope{Actor: p.Username, Global: true})))
		})
	}
}

// apiPermission renders denied or unavailable authorization as JSON.
func apiPermission(w http.ResponseWriter, err error, allowed bool) bool {
	if err != nil && !errors.Is(err, group.ErrForbidden) {
		response.Problem(w, http.StatusServiceUnavailable, "Authorization unavailable.", nil)
		return false
	}
	if err != nil || !allowed {
		response.Problem(w, http.StatusForbidden, "Access denied.", nil)
		return false
	}
	return true
}

// isCrossOriginBrowserWrite rejects unsafe browser-authenticated API requests without the configured origin.
func isCrossOriginBrowserWrite(p apitoken.Principal, r *http.Request, expected *url.URL) bool {
	if p.TokenID != "" || isReadOnlyMethod(r.Method) {
		return false
	}
	return !matchesPublicOrigin(r, expected)
}
