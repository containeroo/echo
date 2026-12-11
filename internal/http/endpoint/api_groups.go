package endpoint

import (
	"net/http"

	"github.com/containeroo/echo/internal/accounts"
	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/internal/group"
)

// groupResponse exposes immutable group identifiers and effective access.
type groupResponse struct {
	// ID is the immutable group identifier.
	ID string `json:"id"`
	// Name is the display name.
	Name string `json:"name"`
	// Role is the current effective role.
	Role group.Role `json:"role"`
	// Managed indicates that deployment YAML controls the group.
	Managed bool `json:"managed,omitempty"`
}

// groupInput contains the mutable group name.
type groupInput struct {
	// Name is the new display name.
	Name string `json:"name"`
}

// ListGroups lists groups visible to the authenticated principal.
func (a API) ListGroups(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Groups.Groups(r.Context(), apitoken.FromContext(r.Context()).Username)
	if a.apiError(w, r, err) {
		return
	}

	out := make([]groupResponse, 0, len(rows))
	for _, g := range rows {
		out = append(out, groupResponse{
			ID:      g.ID,
			Name:    g.Name,
			Role:    g.Role,
			Managed: g.Managed,
		})
	}

	apiJSON(w, http.StatusOK, out)
}

// GetGroup returns an authorized group's metadata.
func (a API) GetGroup(w http.ResponseWriter, r *http.Request) {
	g, err := a.Groups.Group(r.Context(), apitoken.FromContext(r.Context()).Username, r.PathValue("group"))
	if a.apiError(w, r, err) {
		return
	}

	apiJSON(w, http.StatusOK, groupResponse{
		ID:      g.ID,
		Name:    g.Name,
		Role:    g.Role,
		Managed: g.Managed,
	})
}

// CreateGroup creates an instance-owned group and returns its ID.
func (a API) CreateGroup(w http.ResponseWriter, r *http.Request) {
	var input groupInput
	if !apiDecode(w, r, &input) {
		return
	}

	id, err := a.Groups.CreateGroup(r.Context(), apitoken.FromContext(r.Context()).Username, input.Name)
	if a.apiError(w, r, err) {
		return
	}
	a.audit(r, id)

	apiJSON(w, http.StatusCreated, idResponse{ID: id})
}

// UpdateGroup renames an existing group under instance authorization.
func (a API) UpdateGroup(w http.ResponseWriter, r *http.Request) {
	var input groupInput
	if !apiDecode(w, r, &input) {
		return
	}

	id := r.PathValue("group")
	if a.apiError(w, r, a.Groups.RenameGroup(r.Context(), apitoken.FromContext(r.Context()).Username, id, input.Name)) {
		return
	}

	a.audit(r, id)

	w.WriteHeader(http.StatusNoContent)
}

// DeleteGroup deletes an existing group under instance authorization.
func (a API) DeleteGroup(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("group")
	if a.apiError(w, r, a.Groups.DeleteGroup(r.Context(), apitoken.FromContext(r.Context()).Username, id)) {
		return
	}
	a.audit(r, id)

	w.WriteHeader(http.StatusNoContent)
}

// userResponse contains public account directory metadata.
type userResponse struct {
	// Username identifies the account.
	Username string `json:"username"`
	// Enabled permits sign-in.
	Enabled bool `json:"enabled"`
	// Admin indicates instance administration.
	Admin bool `json:"admin"`
	// Founder identifies the initial administrator.
	Founder bool `json:"founder"`
	// HasLocalCredentials indicates a local credential exists.
	HasLocalCredentials bool `json:"has_local_credentials"`
	// HasExternalIdentity indicates a linked external identity.
	HasExternalIdentity bool `json:"has_external_identity"`
}

// ListUsers exposes only account directory metadata to instance administrators.
func (a API) ListUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Accounts.LocalUsers(r.Context(), accounts.User{Name: apitoken.FromContext(r.Context()).Username})
	if a.apiError(w, r, err) {
		return
	}

	out := make([]userResponse, 0, len(rows))
	for _, u := range rows {
		out = append(out, userResponse{
			Username:            u.Username,
			Enabled:             u.Enabled,
			Admin:               u.Admin,
			Founder:             u.Founder,
			HasLocalCredentials: u.HasLocalCredentials,
			HasExternalIdentity: u.HasExternalIdentity,
		})
	}

	apiJSON(w, http.StatusOK, out)
}
