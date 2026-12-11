package middleware

import (
	"errors"
	"net/http"
	"strings"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/http/auth"
)

// RequireAdministrator resolves instance privileges for every protected request.
func RequireAdministrator(repo group.Authorizer, problem func(*http.Request, http.ResponseWriter, int, string)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, _ := auth.CurrentUser(r)
			if repo == nil {
				problem(r, w, http.StatusServiceUnavailable, "Authorization unavailable.")
				return
			}

			allowed, err := repo.IsAdministrator(r.Context(), user.Name)
			if err != nil {
				problem(r, w, http.StatusServiceUnavailable, "Authorization unavailable.")
				return
			}
			if !allowed {
				problem(r, w, http.StatusForbidden, "Instance administrator access required.")
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// AllGroups attaches a read-only aggregate scope for the authenticated account.
func AllGroups(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, _ := auth.CurrentUser(r)
		ctx := group.WithScope(r.Context(), group.Scope{Actor: user.Name})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// GlobalScope restricts global receiver management to instance administrators.
func GlobalScope(repo group.Authorizer, problem func(*http.Request, http.ResponseWriter, int, string)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return RequireAdministrator(repo, problem)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, _ := auth.CurrentUser(r)

			ctx := group.WithScope(r.Context(), group.Scope{
				Actor:  user.Name,
				Global: true,
			})

			next.ServeHTTP(w, r.WithContext(ctx))
		}))
	}
}

// GroupScope authorizes an explicit group path before attaching it to storage operations.
func GroupScope(repo group.Repository, problem func(*http.Request, http.ResponseWriter, int, string)) func(group.Role, http.Handler) http.Handler {
	return func(required group.Role, next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authorizeGroupRequest(repo, problem, required, next, w, r)
		})
	}
}

// authorizeGroupRequest resolves a browser identifier before dispatching the UUID-scoped handler.
func authorizeGroupRequest(
	repo group.Repository,
	problem func(*http.Request, http.ResponseWriter, int, string),
	required group.Role,
	next http.Handler,
	w http.ResponseWriter,
	r *http.Request,
) {
	user, _ := auth.CurrentUser(r)
	if repo == nil {
		problem(r, w, http.StatusServiceUnavailable, "Authorization unavailable.")
		return
	}

	selected, err := repo.GroupByPath(r.Context(), user.Name, r.PathValue("group"))
	if errors.Is(err, group.ErrNotFound) {
		problem(r, w, http.StatusForbidden, "Group access denied.")
		return
	}
	if err != nil {
		problem(r, w, http.StatusServiceUnavailable, "Authorization unavailable.")
		return
	}

	if !selected.Role.Allows(required) {
		problem(r, w, http.StatusForbidden, "Group access denied.")
		return
	}

	if canonicalGroupRedirect(w, r, selected) {
		return
	}

	ctx := group.WithScope(r.Context(), group.Scope{
		Actor:     user.Name,
		GroupID:   selected.ID,
		GroupSlug: selected.Slug,
	})

	next.ServeHTTP(w, r.WithContext(ctx))
}

// canonicalGroupRedirect preserves authorized legacy bookmarks and query strings.
func canonicalGroupRedirect(w http.ResponseWriter, r *http.Request, selected group.Group) bool {
	// Redirect only navigation requests; redirecting writes would lose their submitted body.
	if selected.Slug == "" || r.PathValue("group") == selected.Slug || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return false
	}

	// Appkit strips the mount prefix and rewrites response locations.
	remainder, ok := strings.CutPrefix(r.URL.EscapedPath(), "/groups/")
	if !ok {
		return false
	}
	_, suffix, hasSuffix := strings.Cut(remainder, "/")

	destination := "/groups/" + selected.Slug
	if hasSuffix {
		destination += "/" + suffix
	}

	if r.URL.RawQuery != "" {
		destination += "?" + r.URL.RawQuery
	}

	w.Header().Set("Cache-Control", "private, no-store")
	http.Redirect(w, r, destination, http.StatusSeeOther)

	return true
}
