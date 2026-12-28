package frontend

import (
	"errors"
	"net/http"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
)

// Groups renders instance administration and accepts group creation or deletion.
func Groups(repo group.Repository, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor := currentUser(r).Name

		if r.Method == http.MethodPost {
			mutateGroups(w, r, repo, p, actor)
			return
		}

		groups, err := repo.Groups(r.Context(), actor)
		if err != nil {
			p.failure(r, w, err, "Unable to load groups.")
			return
		}

		p.render(r, w, http.StatusOK, &groupsData{
			Title:         "Groups",
			Page:          "groups",
			User:          actor,
			ManagedGroups: groups,
		})
	}
}

// mutateGroups handles submitted instance group operations.
func mutateGroups(w http.ResponseWriter, r *http.Request, repo group.Repository, p *Pages, actor string) {
	if err := parseForm(w, r, maxIconFormBodySize); err != nil {
		p.formProblem(r, w, http.StatusBadRequest, "Invalid group form.", nil)
		return
	}

	var err error
	switch r.PostForm.Get("operation") {
	case "create":
		err = saveGroup(r, repo, actor, "")
	case "delete":
		if r.PostForm.Get("confirm") != "yes" {
			err = group.ErrInvalid
			break
		}
		err = repo.DeleteGroup(r.Context(), actor, r.PostForm.Get("group"))
	default:
		err = group.ErrInvalid
	}

	finishGroupMutation(p, w, r, err, "/admin/groups")
}

// GroupSettings manages the selected group's name and delegated memberships.
func GroupSettings(repo group.Repository, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		scope := group.FromContext(r.Context())

		if r.Method == http.MethodPost {
			mutateGroupSettings(w, r, repo, p, scope)
			return
		}

		members, err := repo.Members(r.Context(), scope.Actor, scope.GroupID)
		if err != nil {
			finishGroupMutation(p, w, r, err, "")
			return
		}

		p.render(r, w, http.StatusOK, &groupSettingsData{
			Title:   "Group settings",
			Page:    "group-settings",
			User:    scope.Actor,
			Members: members,
		})
	}
}

// mutateGroupSettings handles submitted group settings operations.
func mutateGroupSettings(w http.ResponseWriter, r *http.Request, repo group.Repository, p *Pages, scope group.Scope) {
	if err := parseForm(w, r, maxIconFormBodySize); err != nil {
		p.formProblem(r, w, http.StatusBadRequest, "Invalid group form.", nil)
		return
	}

	var err error
	destination := scopePath(r) + "/settings"
	switch r.PostForm.Get("operation") {
	case "rename":
		err = saveGroup(r, repo, scope.Actor, scope.GroupID)
	case "membership":
		err = repo.SetMembership(r.Context(), scope.Actor, scope.GroupID, r.PostForm.Get("username"), group.Role(r.PostForm.Get("role")))
	default:
		err = group.ErrInvalid
	}

	finishGroupMutation(p, w, r, err, destination)
}

// saveGroup preserves artwork when a name-only form omits the picker.
func saveGroup(r *http.Request, repo group.Repository, actor, id string) error {
	form := r.PostForm
	var artwork *group.Icon
	if form.Has("icon") {
		data, err := decodeIconForm(form.Get("icon_data"))
		if err != nil {
			return err
		}
		artwork = &group.Icon{ID: form.Get("icon"), Color: form.Get("icon_color"), Data: data}
	}
	_, err := repo.SaveGroup(r.Context(), actor, id, form.Get("name"), artwork)
	return err
}

// DeleteSignal removes a signal after explicit user confirmation.
func DeleteSignal(repo signal.SignalMutations, p *Pages) http.HandlerFunc {
	return deleteResource(p, func(r *http.Request, id string) error { return repo.DeleteSignal(r.Context(), id) }, signalListPath)
}

// DeleteReceiver removes a receiver after explicit user confirmation.
func DeleteReceiver(repo signal.ReceiverMutations, p *Pages) http.HandlerFunc {
	return deleteResource(p, func(r *http.Request, id string) error { return repo.DeleteReceiver(r.Context(), id) }, func(r *http.Request) string { return scopePath(r) + "/receivers" })
}

// deleteResource bounds destructive form input and checks its confirmation.
func deleteResource(p *Pages, remove func(*http.Request, string) error, destination func(*http.Request) string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := parseForm(w, r, maxFormBodySize); err != nil {
			p.formProblem(r, w, http.StatusBadRequest, "Invalid deletion form.", nil)
			return
		}

		if r.PostForm.Get("confirm") != "yes" {
			p.formProblem(r, w, http.StatusBadRequest, "Confirm deletion first.", nil)
			return
		}

		finishGroupMutation(p, w, r, remove(r, r.PostForm.Get("id")), destination(r))
	}
}

// finishGroupMutation maps authorization and validation failures to safe browser responses.
func finishGroupMutation(p *Pages, w http.ResponseWriter, r *http.Request, err error, destination string) {
	switch {
	case err == nil:
		p.redirect(w, r, destination)
	case errors.Is(err, group.ErrQuota):
		p.formProblem(r, w, http.StatusConflict, "The group has reached its resource quota.", nil)
	case errors.Is(err, group.ErrManaged):
		p.formProblem(r, w, http.StatusForbidden, "Resource is managed by configuration.", nil)
	case errors.Is(err, group.ErrForbidden):
		p.formProblem(r, w, http.StatusForbidden, "Access denied.", nil)
	case errors.Is(err, signal.ErrUnknown):
		p.formProblem(r, w, http.StatusNotFound, "Resource not found.", nil)
	case errors.Is(err, group.ErrInvalid), errors.Is(err, signal.ErrInvalid):
		p.formProblem(r, w, http.StatusBadRequest, "Invalid operation. Check the submitted values.", nil)
	default:
		p.failure(r, w, err, "Unable to complete operation.")
	}
}

// GroupHome redirects the readable group root to its signal dashboard.
func GroupHome(p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { p.redirect(w, r, scopePath(r)+"/signals") }
}
