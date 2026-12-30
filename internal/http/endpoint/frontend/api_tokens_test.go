package frontend

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/apitoken"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAPITokenDocumentation(t *testing.T) {
	t.Parallel()

	t.Run("personal", func(t *testing.T) {
		t.Parallel()

		assertTokenDocumentation(t, apitoken.Personal, "")
	})

	t.Run("group", func(t *testing.T) {
		t.Parallel()

		assertTokenDocumentation(t, apitoken.Group, "")
	})

	t.Run("instance", func(t *testing.T) {
		t.Parallel()

		assertTokenDocumentation(t, apitoken.AllKinds, "")
	})

	t.Run("newly issued token", func(t *testing.T) {
		t.Parallel()

		assertTokenDocumentation(t, apitoken.Personal, "fixture-token")
	})
}

// assertTokenDocumentation checks links and examples without embedding a real credential.
func assertTokenDocumentation(t *testing.T, kind apitoken.Kind, token string) {
	t.Helper()

	pages, err := NewPages(testPagesConfig(t, "/hb", slog.Default(), ""))
	require.NoError(t, err)

	var body bytes.Buffer
	data := tokenData{
		Page:        "api-tokens",
		Prefix:      "/hb",
		APIBase:     "https://echo.example.org/hb",
		Theme:       pages.catalog[0],
		TokenKind:   kind,
		NewAPIToken: token,
	}
	if token == "" {
		data.APITokens = []apitoken.Entry{{ID: "automation", Name: "Automation", Kind: kind}}
	}
	renderErr := pages.templates["api-tokens"].ExecuteTemplate(&body, "base", data)
	require.NoError(t, renderErr)

	root := parseRenderedHTML(t, body.String())
	requireElement(t, root, "a", map[string]string{"href": "/hb/api/docs"})
	requireElement(t, root, "a", map[string]string{"href": "/hb/api/openapi.yaml"})

	assert.Contains(t, body.String(), "https://echo.example.org/hb/api/v1/groups")
	assert.Contains(t, body.String(), "$ECHO_API_TOKEN")
	if token == "" {
		requireElement(t, root, "th", map[string]string{"class": "action-column"})
		requireElement(t, root, "td", map[string]string{"class": "action-column"})
		_, afterTable, found := strings.Cut(body.String(), "</table>")
		require.True(t, found)
		assert.Contains(t, afterTable, `class="muted resource-help"`)
	}

	if kind == apitoken.AllKinds {
		assert.Contains(t, body.String(), `<th data-sort="owner">Owner</th>`)
		assert.Contains(t, body.String(), "New instance API token")
	}
}

func TestTokenInput(t *testing.T) {
	t.Parallel()

	t.Run("instance token ignores personal scope and accepts no expiration", func(t *testing.T) {
		t.Parallel()

		request := &http.Request{PostForm: url.Values{
			"name":       {"Automation"},
			"permission": {"write"},
			"scope":      {"selected"},
			"group":      {"ignored"},
			"expiry":     {"never"},
		}}
		input, err := tokenInput(request, apitoken.AllKinds, "")
		require.NoError(t, err)
		assert.Equal(t, apitoken.Instance, input.Kind)
		assert.False(t, input.ReadOnly)
		assert.Empty(t, input.GroupIDs)
		assert.Nil(t, input.ExpiresAt)
	})

	t.Run("personal token preserves explicit group selection", func(t *testing.T) {
		t.Parallel()

		request := &http.Request{PostForm: url.Values{
			"name":       {"Automation"},
			"permission": {"read"},
			"scope":      {"selected"},
			"group":      {"first", "second"},
			"expiry":     {"90"},
		}}
		before := time.Now().AddDate(0, 0, 90)
		input, err := tokenInput(request, apitoken.Personal, "")
		require.NoError(t, err)
		require.NotNil(t, input.ExpiresAt)
		assert.True(t, input.ReadOnly)
		assert.False(t, input.AllGroups)
		assert.Equal(t, []string{"first", "second"}, input.GroupIDs)
		assert.False(t, input.ExpiresAt.Before(before))
		assert.False(t, input.ExpiresAt.After(time.Now().AddDate(0, 0, 90)))
	})

	t.Run("rejects unknown personal scope", func(t *testing.T) {
		t.Parallel()

		request := &http.Request{PostForm: url.Values{
			"name":       {"Automation"},
			"permission": {"read"},
			"scope":      {"unknown"},
			"expiry":     {"never"},
		}}
		_, err := tokenInput(request, apitoken.Personal, "")
		require.ErrorIs(t, err, apitoken.ErrInvalid)
	})

	t.Run("rejects arbitrary expiration choice", func(t *testing.T) {
		t.Parallel()

		request := &http.Request{PostForm: url.Values{
			"name":       {"Automation"},
			"permission": {"write"},
			"expiry":     {"31"},
		}}
		_, err := tokenInput(request, apitoken.Instance, "")
		require.ErrorIs(t, err, apitoken.ErrInvalid)
	})
}

func TestTokenPageDetails(t *testing.T) {
	t.Parallel()
	t.Run("group uses canonical scope", func(t *testing.T) {
		t.Parallel()
		title, path := tokenPageDetails(apitoken.Group, "/groups/hq")
		assert.Equal(t, "Group API tokens", title)
		assert.Equal(t, "/groups/hq/settings/api-tokens", path)
	})
	t.Run("personal", func(t *testing.T) {
		t.Parallel()
		title, path := tokenPageDetails(apitoken.Personal, "")
		assert.Equal(t, "Personal API tokens", title)
		assert.Equal(t, "/account/api-tokens", path)
	})
	t.Run("instance", func(t *testing.T) {
		t.Parallel()
		title, path := tokenPageDetails(apitoken.Instance, "/admin")
		assert.Equal(t, "Instance API tokens", title)
		assert.Equal(t, "/admin/api-tokens", path)
	})
}

func TestShortTokenExpiration(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

	day, err := tokenExpiration("1", now)
	require.NoError(t, err)
	require.Equal(t, now.AddDate(0, 0, 1), *day)

	week, err := tokenExpiration("7", now)
	require.NoError(t, err)
	require.Equal(t, now.AddDate(0, 0, 7), *week)
}
