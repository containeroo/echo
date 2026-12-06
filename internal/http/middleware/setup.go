package middleware

import (
	"net/http"

	"github.com/containeroo/echo/internal/http/auth"
)

// RedirectToSetup routes uninitialized deployments to bootstrap before external authentication.
func RedirectToSetup(identity *auth.Service) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if identity.SetupRequired() {
				http.Redirect(w, r, "/setup", http.StatusSeeOther)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
