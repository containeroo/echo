package endpoint

import (
	"net/http"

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

// secretResponse contains non-sensitive secret metadata.
type secretResponse struct {
	// Name is the immutable reference name.
	Name string `json:"name"`
	// Source identifies the credential provider.
	Source secret.Source `json:"source"`
	// UsedBy counts referencing receivers.
	UsedBy int64 `json:"used_by"`
}

// secretView contains only non-sensitive credential metadata.
func secretView(s secret.Entry) secretResponse {
	return secretResponse{
		Name:   s.Name,
		Source: s.Source,
		UsedBy: s.UsedBy,
	}
}

// ListSecrets lists metadata without resolving or decrypting any credential.
func (a API) ListSecrets(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Secrets.Secrets(r.Context())
	if a.apiError(w, r, err) {
		return
	}

	out := make([]secretResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, secretView(row))
	}

	apiJSON(w, http.StatusOK, out)
}

// GetSecret returns one secret's metadata only.
func (a API) GetSecret(w http.ResponseWriter, r *http.Request) {
	entry, err := a.Secrets.SecretMetadata(r.Context(), r.PathValue("name"))
	if a.apiError(w, r, err) {
		return
	}

	apiJSON(w, http.StatusOK, secretView(entry))
}

// secretNameResponse returns the created reference name.
type secretNameResponse struct {
	// Name identifies the created secret.
	Name string `json:"name"`
}

// CreateSecret stores a credential or administrator-approved binding.
func (a API) CreateSecret(w http.ResponseWriter, r *http.Request) {
	var i secretInput
	if !apiDecode(w, r, &i) {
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

	apiJSON(w, http.StatusCreated, secretNameResponse{Name: i.Name})
}

// UpdateSecret replaces a value without changing its immutable source or name.
func (a API) UpdateSecret(w http.ResponseWriter, r *http.Request) {
	var i secretReplacement
	if !apiDecode(w, r, &i) {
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
