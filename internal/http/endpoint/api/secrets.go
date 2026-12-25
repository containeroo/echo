package api

import (
	"net/http"

	contract "github.com/containeroo/echo/internal/http/endpoint/contract"
	response "github.com/containeroo/echo/internal/http/response"
	"github.com/containeroo/echo/internal/secret"
)

// secretInput is a write-only credential or binding definition.
type secretInput struct {
	// Name is the immutable reference name on creation.
	Name string `json:"name"`
	// Source selects encrypted, env or file on creation.
	Source secret.Source `json:"source"`
	// Value supplies the credential or deployment binding.
	Value string `json:"value"`
}

// ListSecrets lists metadata without resolving or decrypting any credential.
func (a API) ListSecrets(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Secrets.Secrets(r.Context())
	if a.apiError(w, r, err) {
		return
	}

	response.JSON(w, http.StatusOK, contract.SecretViews(rows))
}

// GetSecret returns one secret's metadata only.
func (a API) GetSecret(w http.ResponseWriter, r *http.Request) {
	entry, err := a.Secrets.SecretMetadata(r.Context(), r.PathValue("name"))
	if a.apiError(w, r, err) {
		return
	}

	response.JSON(w, http.StatusOK, contract.SecretView(entry))
}

// secretNameResponse returns the created reference name.
type secretNameResponse struct {
	// Name identifies the created secret.
	Name string `json:"name"`
}

// CreateSecret stores a credential or administrator-approved binding.
func (a API) CreateSecret(w http.ResponseWriter, r *http.Request) {
	var i secretInput
	if !response.DecodeJSON(w, r, &i, response.MaxJSONBodySize) {
		return
	}

	if a.apiError(w, r, a.Secrets.CreateSecret(r.Context(), secret.Input{
		Name:   i.Name,
		Source: i.Source,
		Value:  i.Value,
	})) {
		return
	}
	a.audit(r, i.Name)

	response.JSON(w, http.StatusCreated, secretNameResponse{Name: i.Name})
}

// UpdateSecret replaces a value without changing its immutable source or name.
func (a API) UpdateSecret(w http.ResponseWriter, r *http.Request) {
	var i secretReplacement
	if !response.DecodeJSON(w, r, &i, response.MaxJSONBodySize) {
		return
	}

	name := r.PathValue("name")
	if a.apiError(w, r, a.Secrets.RotateSecret(r.Context(), name, i.Value)) {
		return
	}
	a.audit(r, name)

	w.WriteHeader(http.StatusNoContent)
}

// DeleteSecret refuses to delete credentials still referenced by receivers.
func (a API) DeleteSecret(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if a.apiError(w, r, a.Secrets.DeleteSecret(r.Context(), name)) {
		return
	}
	a.audit(r, name)

	w.WriteHeader(http.StatusNoContent)
}

// secretReplacement contains only a replacement secret value.
type secretReplacement struct {
	// Value supplies the replacement credential or deployment binding.
	Value string `json:"value"`
}
