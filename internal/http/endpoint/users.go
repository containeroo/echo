package endpoint

import (
	"errors"
	"net/http"

	appkitauth "github.com/containeroo/appkit/auth"

	"github.com/containeroo/echo/internal/accounts"
	"github.com/containeroo/echo/internal/http/auth"
)

// Users serves the local administrator directory and its account management forms.
func Users(identity *auth.Service, pages *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor := currentUser(r)
		if actor.Name == "" {
			NotFound(pages)(w, r)
			return
		}
		if r.Method == http.MethodPost {
			submitUserMutation(w, r, identity, pages, actor)
			return
		}

		users, err := identity.Accounts.LocalUsers(r.Context(), actor)
		if err != nil {
			pages.failure(r, w, err, "Unable to list users.")
			return
		}

		links, err := identity.Accounts.IdentityLinks(r.Context())
		if err != nil {
			pages.failure(r, w, err, "Unable to list mappings.")
			return
		}

		pending, err := identity.Accounts.PendingIdentities(r.Context())
		if err != nil {
			pages.failure(r, w, err, "Unable to list pending identities.")
			return
		}

		pages.render(r, w, http.StatusOK, &usersData{
			Title:               "User administration",
			Page:                "users",
			User:                actor.Name,
			Users:               users,
			Links:               links,
			Pending:             pending,
			LocalLoginEnabled:   identity.LocalLoginEnabled(),
			RegistrationEnabled: identity.RegistrationEnabled(),
		})
	}
}

// submitUserMutation handles account operations and maps their errors.
func submitUserMutation(w http.ResponseWriter, r *http.Request, identity *auth.Service, pages *Pages, actor auth.User) {
	if err := parseForm(w, r, maxFormBodySize); err != nil {
		pages.formProblem(r, w, http.StatusBadRequest, "Invalid user form.", nil)
		return
	}

	err := updateUser(identity, r, actor)
	if err == nil {
		pages.redirect(w, r, "/admin/users")
		return
	}

	switch {
	case errors.Is(err, appkitauth.ErrForbidden):
		pages.formProblem(r, w, http.StatusForbidden, "This operation is not available.", nil)
	case errors.Is(err, accounts.ErrUsernameTaken):
		pages.formProblem(r, w, http.StatusConflict, "Username already exists.", nil)
	case errors.Is(err, accounts.ErrAccountUnavailable):
		pages.formProblem(r, w, http.StatusConflict, "This account cannot be changed.", nil)
	case errors.Is(err, accounts.ErrInvalidLocalInput):
		pages.formProblem(r, w, http.StatusBadRequest, "Check the submitted account details and any password requirements.", nil)
	default:
		pages.failure(r, w, err, "Unable to update user.")
	}

}

// updateUser applies an explicit account operation from the submitted form.
func updateUser(identity *auth.Service, r *http.Request, actor auth.User) error {
	name := r.PostForm.Get("username")
	switch r.PostForm.Get("operation") {
	case "link", "unlink":
		return identity.Accounts.UpdateIdentity(r.Context(), actor, name, r.PostForm.Get("subject"), r.PostForm.Get("operation") == "link")
	case "approve":
		return identity.Accounts.ApproveExternalAccount(r.Context(), actor, name, r.PostForm.Get("subject"))
	case "create":
		return identity.Accounts.CreateLocalUser(r.Context(), actor, name, r.PostForm.Get("password"))
	case "promote":
		return identity.Accounts.SetAdministrator(r.Context(), actor, name, true)
	case "demote":
		return identity.Accounts.SetAdministrator(r.Context(), actor, name, false)
	case "enable":
		return identity.Accounts.SetLocalAccess(r.Context(), actor, name, true)
	case "disable":
		return identity.Accounts.SetLocalAccess(r.Context(), actor, name, false)
	default:
		return accounts.ErrInvalidLocalInput
	}
}
