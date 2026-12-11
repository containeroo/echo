package endpoint

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
)

// pingTokenFromForm resolves the requested token operation without exposing existing digests.
func pingTokenFromForm(form url.Values, secure bool) (string, error) {
	if !secure {
		return "", nil
	}

	action := form.Get("token_action")
	if action == "" && form.Get("id") == "" {
		action = "generate"
	}

	return credentialFromForm(action, form.Get("ping_token"), "ping_token")
}

// signingKeyFromForm resolves an optional new signing key.
func signingKeyFromForm(form url.Values) (string, error) {
	if form.Get("key_action") == "disabled" {
		return "", nil
	}

	if form.Get("key_action") == "custom" && strings.Contains(form.Get("signing_key"), "${") {
		value := form.Get("signing_key")
		if _, err := secret.Expand(value, func(string) (string, error) { return "", nil }); err != nil {
			return "", signal.InvalidField("signing_key", "Use valid ${name} references.")
		}
		return value, nil
	}

	return credentialFromForm(form.Get("key_action"), form.Get("signing_key"), "signing_key")
}

// credentialFromForm validates custom credentials and generates random ones on demand.
func credentialFromForm(action, value, field string) (string, error) {
	switch action {
	case "", "keep":
		return "", nil
	case "generate":
		return security.Generate()
	case "custom":
		if !security.ValidSecret(value) {
			return "", signal.InvalidField(field, "Use a random secret of 32–256 URL-safe characters.")
		}
		return value, nil
	default:
		return "", signal.InvalidField(field, "Select a valid credential operation.")
	}
}

// pingTokenResponse returns a newly issued ping token and navigation target.
type pingTokenResponse struct {
	// PingToken contains the one-time credential.
	PingToken string `json:"ping_token"`
	// Redirect is the destination after acknowledgement.
	Redirect string `json:"redirect"`
}

// showPingToken returns a newly saved token only once, without caching or URL parameters.
func (p *Pages) showPingToken(w http.ResponseWriter, r *http.Request, token, destination string) {
	w.Header().Set("Cache-Control", "private, no-store")

	if strings.Contains(r.Header.Get("Accept"), "application/json") {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(pingTokenResponse{PingToken: token, Redirect: p.prefix + destination})
		return
	}

	p.render(r, w, http.StatusOK, &pingTokenData{
		Title:      "Signal token",
		Page:       "ping-token",
		User:       currentUser(r).Name,
		PingToken:  token,
		ReturnPath: destination,
	})
}
