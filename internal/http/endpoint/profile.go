package endpoint

import (
	"errors"
	"net/http"

	"github.com/containeroo/echo/internal/accounts"
	"github.com/containeroo/echo/internal/http/auth"
)

// SaveProfile updates the authenticated user's display name without changing identity or permissions.
func SaveProfile(identity *auth.Service, pages *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := parseForm(w, r, maxFormBodySize); err != nil {
			pages.formProblem(r, w, http.StatusBadRequest, "Invalid profile form.", nil)
			return
		}
		if !r.PostForm.Has("displayName") {
			pages.formProblem(r, w, http.StatusBadRequest, "Display name field is required.", nil)
			return
		}
		err := identity.Accounts.UpdateDisplayName(r.Context(), currentUser(r), r.PostForm.Get("displayName"))
		if errors.Is(err, accounts.ErrInvalidLocalInput) {
			pages.formProblem(r, w, http.StatusBadRequest, "Display name must contain at most 100 characters and no control characters.", nil)
			return
		}
		if err != nil {
			pages.failure(r, w, err, "Unable to update the display name.")
			return
		}
		pages.redirect(w, r, "/preferences")
	}
}
