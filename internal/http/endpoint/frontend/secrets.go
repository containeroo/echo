package frontend

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/containeroo/echo/internal/group"
	contract "github.com/containeroo/echo/internal/http/endpoint/contract"
	"github.com/containeroo/echo/internal/http/response"
	"github.com/containeroo/echo/internal/secret"
)

// Secrets renders metadata and handles authorized creation, editing, revelation and deletion.
func Secrets(repo secret.Repository, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if repo == nil {
			p.Problem(r, w, http.StatusServiceUnavailable, "Secret storage unavailable.")
			return
		}

		if r.Method == http.MethodPost {
			submitSecretMutation(w, r, repo, p)
			return
		}

		entries, err := repo.Secrets(r.Context())
		if err != nil {
			finishSecretMutation(p, w, r, err)
			return
		}

		if r.Header.Get("Accept") == "application/json" {
			writeSecretCatalog(w, entries)
			return
		}

		p.render(r, w, http.StatusOK, &secretsData{
			Page:    "secrets",
			Title:   "Secrets",
			User:    currentUser(r).Name,
			Secrets: entries,
		})
	}
}

// maxSecretFormBodySize permits percent-encoded credentials up to the domain limit plus form metadata.
const maxSecretFormBodySize = 4 * secret.MaxValueSize

// submitSecretMutation handles bounded secret forms and explicit revelation.
func submitSecretMutation(w http.ResponseWriter, r *http.Request, repo secret.Repository, p *Pages) {
	if err := parseForm(w, r, maxSecretFormBodySize); err != nil {
		p.formProblem(r, w, http.StatusBadRequest, "Invalid secret form.", nil)
		return
	}

	if r.PostForm.Get("operation") == "reveal" {
		revealSecret(repo, w, r)
		return
	}

	if r.PostForm.Get("operation") == "create-inline" {
		if r.Header.Get("Accept") != "application/json" {
			p.formProblem(r, w, http.StatusNotAcceptable, "Request a JSON response.", nil)
			return
		}
		err := mutateSecret(repo, r)
		if err != nil {
			finishSecretMutation(p, w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		w.WriteHeader(http.StatusNoContent)
		return
	}

	finishSecretMutation(p, w, r, mutateSecret(repo, r))
}

// secretValueResponse contains an explicitly requested secret value.
type secretValueResponse struct {
	// Value contains the authorized credential or binding.
	Value string `json:"value"`
}

// revealSecret returns a credential only for an explicit JSON POST without caching or redirects.
func revealSecret(repo secret.Repository, w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	if r.Header.Get("Accept") != "application/json" {
		response.Problem(w, http.StatusNotAcceptable, "Request a JSON response.", nil)
		return
	}

	value, err := repo.SecretValue(r.Context(), r.PostForm.Get("name"))
	switch {
	case err == nil:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(secretValueResponse{Value: value})
	case errors.Is(err, group.ErrForbidden):
		response.Problem(w, http.StatusForbidden, "Secret access denied.", nil)
	case errors.Is(err, secret.ErrUnavailable):
		response.Problem(w, http.StatusNotFound, "Secret unavailable.", nil)
	case errors.Is(err, secret.ErrInvalid):
		response.Problem(w, http.StatusBadRequest, "Invalid secret name.", nil)
	default:
		response.Problem(w, http.StatusInternalServerError, "Unable to read secret.", nil)
	}
}

// mutateSecret dispatches a submitted operation without reflecting credential values.
func mutateSecret(repo secret.Repository, r *http.Request) error {
	name := r.PostForm.Get("name")
	value := r.PostForm.Get("value")

	switch r.PostForm.Get("operation") {
	case "create", "create-inline":
		return repo.CreateSecret(r.Context(), secret.Input{
			Name:   name,
			Source: secret.Source(r.PostForm.Get("source")),
			Value:  value,
		})
	case "rotate":
		return repo.RotateSecret(r.Context(), name, value)
	case "delete":
		if r.PostForm.Get("confirm") != "yes" {
			return secret.ErrInvalid
		}
		return repo.DeleteSecret(r.Context(), name)
	default:
		return secret.ErrInvalid
	}
}

// finishSecretMutation maps failures to safe, actionable messages without logging values or bindings.
func finishSecretMutation(p *Pages, w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case err == nil:
		p.redirect(w, r, scopePath(r)+"/secrets")
	case errors.Is(err, group.ErrQuota):
		p.formProblem(r, w, http.StatusConflict, "The group has reached its resource quota.", nil)
	case errors.Is(err, group.ErrManaged):
		p.formProblem(r, w, http.StatusForbidden, "Resource is managed by configuration.", nil)
	case errors.Is(err, group.ErrForbidden):
		p.formProblem(r, w, http.StatusForbidden, "Secret access denied.", nil)
	case errors.Is(err, secret.ErrExists):
		p.formProblem(r, w, http.StatusConflict, "A secret with this name already exists.", map[string]string{"name": "Choose another name."})
	case errors.Is(err, secret.ErrInUse):
		p.formProblem(r, w, http.StatusConflict, "Remove this secret from its receivers before deleting it.", nil)
	case errors.Is(err, secret.ErrUnavailable):
		p.formProblem(r, w, http.StatusNotFound, "Secret not found.", nil)
	case errors.Is(err, secret.ErrInvalid):
		p.formProblem(r, w, http.StatusBadRequest, "Check the secret name, source and value. External bindings must use permitted environment names or mounted filenames.", nil)
	default:
		p.failure(r, w, errors.New("secret storage operation failed"), "Unable to complete secret operation.")
	}
}

// writeSecretCatalog returns scoped metadata without credential values or receiver identities.
func writeSecretCatalog(w http.ResponseWriter, entries []secret.Entry) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_ = json.NewEncoder(w).Encode(contract.SecretViews(entries))
}

// EnvironmentPolicy returns only the static environment binding rules for administrator editors.
func EnvironmentPolicy(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	_ = json.NewEncoder(w).Encode(secret.EnvironmentBindingPolicy())
}
