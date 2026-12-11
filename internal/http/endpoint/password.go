package endpoint

import (
	"errors"
	"net/http"

	appkitauth "github.com/containeroo/appkit/auth"

	"github.com/containeroo/echo/internal/accounts"
	"github.com/containeroo/echo/internal/http/auth"
)

// PasswordPage serves the password change form for a local administrator.
func PasswordPage(identity *auth.Service, pages *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := currentUser(r)
		if !identity.Accounts.CanChangeLocalPassword(user) {
			NotFound(pages)(w, r)
			return
		}

		pages.render(r, w, http.StatusOK, &preferencesData{
			Themes:    pages.catalog,
			Title:     "Preferences",
			Page:      "password",
			User:      user.Name,
			LocalUser: true,
		})
	}
}

// ChangePassword verifies the old credential and revokes the current user's sessions after rotation.
func ChangePassword(identity *auth.Service, pages *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := currentUser(r)

		if !identity.Accounts.CanChangeLocalPassword(user) {
			NotFound(pages)(w, r)
			return
		}

		if err := parseForm(w, r, maxFormBodySize); err != nil {
			pages.Problem(r, w, http.StatusBadRequest, "Invalid password form.")
			return
		}

		current := r.FormValue("currentPassword")
		newPassword := r.FormValue("newPassword")
		if newPassword != r.FormValue("confirmPassword") {
			passwordError(r, w, pages, user, "New passwords do not match.")
			return
		}

		if err := identity.Accounts.ChangeLocalPassword(r.Context(), user, current, newPassword); err != nil {
			handlePasswordChangeError(r, w, pages, user, err)
			return
		}

		// The transaction has revoked this user's sessions; clear the current browser cookie.
		if err := identity.Logout(w, r); err != nil {
			pages.failure(r, w, err, "Unable to clear browser session.")
			return
		}

		pages.redirect(w, r, passwordChangedDestination(identity))
	}
}

// handlePasswordChangeError maps credential failures to actionable form errors.
func handlePasswordChangeError(r *http.Request, w http.ResponseWriter, pages *Pages, user auth.User, err error) {
	switch {
	case errors.Is(err, appkitauth.ErrInvalidCredentials):
		passwordError(r, w, pages, user, "Current password is incorrect.")
	case errors.Is(err, accounts.ErrInvalidLocalInput):
		passwordError(r, w, pages, user, "New password must contain 12–72 characters. Accented letters and emoji may reduce the maximum length. It cannot contain only whitespace.")
	default:
		pages.failure(r, w, err, "Unable to update the password.")
	}
}

// passwordChangedDestination selects the local login route for the active authentication mode.
func passwordChangedDestination(identity *auth.Service) string {
	if identity.Mode() != appkitauth.ModeLocal {
		return "/auth/local?changed=1"
	}
	return "/login?changed=1"
}

// passwordError renders a validation failure without disclosing credentials.
func passwordError(r *http.Request, w http.ResponseWriter, pages *Pages, user auth.User, message string) {
	pages.render(r, w, http.StatusBadRequest, &preferencesData{
		Themes:    pages.catalog,
		Title:     "Preferences",
		Page:      "password",
		User:      user.Name,
		LocalUser: true,
		Error:     message,
	})
}

// Preferences displays the signed-in user's account settings for the active authentication mode.
func Preferences(pages *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pages.render(r, w, http.StatusOK, &preferencesData{
			Themes: pages.catalog,
			Title:  "Preferences",
			Page:   "password",
			User:   currentUser(r).Name,
		})
	}
}
