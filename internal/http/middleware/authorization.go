package middleware

import (
	"net/http"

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
func GroupScope(repo group.Authorizer, problem func(*http.Request, http.ResponseWriter, int, string)) func(group.Role, http.Handler) http.Handler {
	return func(required group.Role, next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, _ := auth.CurrentUser(r)

			id := r.PathValue("group")
			if repo == nil {
				problem(r, w, http.StatusServiceUnavailable, "Authorization unavailable.")
				return
			}

			role, err := repo.GroupRole(r.Context(), user.Name, id)
			if err != nil {
				problem(r, w, http.StatusServiceUnavailable, "Authorization unavailable.")
				return
			}

			if !role.Allows(required) {
				problem(r, w, http.StatusForbidden, "Group access denied.")
				return
			}
			ctx := group.WithScope(r.Context(), group.Scope{
				Actor:   user.Name,
				GroupID: id,
			})

			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
