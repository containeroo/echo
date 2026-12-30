package frontend

import (
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/internal/group"
)

const (
	// defaultTokenDays defines the default token days.
	defaultTokenDays = 7
)

const (
	// tokenExpiryMonthDays sets the short token expiration in calendar days.
	tokenExpiryMonthDays = 30
	// tokenExpiryQuarterDays sets the default token expiration in calendar days.
	tokenExpiryQuarterDays = 90
	// tokenExpiryYearDays sets the long token expiration in calendar days.
	tokenExpiryYearDays = 365
)

// APITokens renders browser-only token management and one-time credential issuance.
func APITokens(repo apitoken.Repository, p *Pages, kind apitoken.Kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor := currentUser(r).Name
		groupID := group.FromContext(r.Context()).GroupID
		title, path := tokenPageDetails(kind, scopePath(r))
		data := tokenData{
			Page:      "api-tokens",
			Title:     title,
			User:      actor,
			TokenKind: kind,
			TokenPath: path,
		}

		if r.Method == http.MethodPost {
			mutateAPITokens(w, r, repo, p, actor, kind, groupID, data)
			return
		}

		entries, err := repo.Tokens(r.Context(), actor, kind, groupID)
		if tokenPageError(p, w, r, err) {
			return
		}
		data.APITokens = entries

		p.render(r, w, http.StatusOK, &data)
	}
}

// mutateAPITokens handles issuance and revocation without exposing credentials in redirects.
func mutateAPITokens(w http.ResponseWriter, r *http.Request, repo apitoken.Repository, p *Pages, actor string, kind apitoken.Kind, groupID string, data tokenData) {
	if err := parseForm(w, r, maxFormBodySize); err != nil {
		p.Problem(r, w, http.StatusBadRequest, "Invalid token form.")
		return
	}

	switch r.PostForm.Get("operation") {
	case "create":
		input, err := tokenInput(r, kind, groupID)
		if err != nil {
			p.Problem(r, w, http.StatusBadRequest, "Invalid token configuration.")
			return
		}

		entry, value, err := repo.CreateToken(r.Context(), actor, input)
		if tokenPageError(p, w, r, err) {
			return
		}

		p.logger.InfoContext(r.Context(), "API token created",
			"event", "api_token_created",
			"token_id", entry.ID,
			"owner_type", entry.Kind,
			"actor", actor,
			"group_id", entry.GroupID,
		)

		// Render once instead of redirecting with a credential in a URL or session.
		data.NewAPIToken = value
		data.TokenName = entry.Name

		p.render(r, w, http.StatusCreated, &data)

		return
	case "revoke":
		id := r.PostForm.Get("id")

		if r.PostForm.Get("confirm") != "yes" {
			p.Problem(r, w, http.StatusBadRequest, "Confirm token revocation.")
			return
		}

		if tokenPageError(p, w, r, repo.RevokeToken(r.Context(), actor, kind, groupID, id)) {
			return
		}

		p.logger.InfoContext(r.Context(), "API token revoked",
			"event", "api_token_revoked",
			"token_id", id,
			"actor", actor,
		)

		p.redirect(w, r, data.TokenPath)

		return
	default:
		p.Problem(r, w, http.StatusBadRequest, "Invalid token operation.")
		return
	}
}

// tokenPageDetails pairs each token scope with its heading and management route.
func tokenPageDetails(kind apitoken.Kind, scope string) (title, path string) {
	switch kind {
	case apitoken.Personal:
		return "Personal API tokens", "/account/api-tokens"
	case apitoken.Group:
		return "Group API tokens", scope + "/settings/api-tokens"
	default:
		return "Instance API tokens", "/admin/api-tokens"
	}
}

// tokenInput parses bounded server-owned permission and expiration choices.
func tokenInput(r *http.Request, kind apitoken.Kind, groupID string) (apitoken.Input, error) {
	if kind == apitoken.AllKinds {
		kind = apitoken.Instance
	}

	input := apitoken.Input{
		Kind:        kind,
		GroupID:     groupID,
		Name:        r.PostForm.Get("name"),
		Description: r.PostForm.Get("description"),
	}

	switch r.PostForm.Get("permission") {
	case "read":
		input.ReadOnly = true
	case "write":
	default:
		return input, apitoken.ErrInvalid
	}

	if err := applyTokenScope(&input, r.PostForm); err != nil {
		return input, err
	}

	now := time.Now()
	expiry, err := tokenExpiration(r.PostForm.Get("expiry"), now)
	if err != nil {
		return input, err
	}
	input.ExpiresAt = expiry

	return input, input.Validate(now)
}

// applyTokenScope interprets group selection only for personal tokens.
func applyTokenScope(input *apitoken.Input, form url.Values) error {
	if input.Kind != apitoken.Personal {
		return nil
	}

	switch form.Get("scope") {
	case "all":
		input.AllGroups = true
	case "selected":
		input.GroupIDs = form["group"]
	default:
		return apitoken.ErrInvalid
	}
	return nil
}

// tokenExpiration translates the server-owned expiration choices into calendar dates.
func tokenExpiration(choice string, now time.Time) (*time.Time, error) {
	var days int
	switch choice {
	case "1":
		days = 1
	case "7":
		days = defaultTokenDays
	case "30":
		days = tokenExpiryMonthDays
	case "90":
		days = tokenExpiryQuarterDays
	case "365":
		days = tokenExpiryYearDays
	case "never":
		return nil, nil
	default:
		return nil, apitoken.ErrInvalid
	}
	expiry := now.AddDate(0, 0, days)
	return &expiry, nil
}

// tokenPageError maps token management failures without logging credentials.
func tokenPageError(p *Pages, w http.ResponseWriter, r *http.Request, err error) bool {
	if err == nil {
		return false
	}

	switch {
	case errors.Is(err, group.ErrForbidden):
		p.Problem(r, w, http.StatusForbidden, "Token management access denied.")
	case errors.Is(err, apitoken.ErrInvalid):
		p.Problem(r, w, http.StatusBadRequest, "Invalid token configuration.")
	case errors.Is(err, apitoken.ErrNotFound):
		p.Problem(r, w, http.StatusNotFound, "Token not found.")
	default:
		p.Problem(r, w, http.StatusInternalServerError, "Token management unavailable.")
	}

	return true
}
