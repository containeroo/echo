package frontend

import (
	"bytes"
	"html/template"
	"log/slog"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/web"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/html"
)

func TestParseTemplates(t *testing.T) {
	t.Parallel()

	t.Run("pages have independent blocks", func(t *testing.T) {
		t.Parallel()

		assets := fstest.MapFS{
			"templates/layouts/base.html": {
				Data: []byte(`{{define "base"}}{{block "head" .}}{{end}}|{{block "content" .}}{{end}}{{end}}`),
			},
			"templates/components/shared.html": {Data: []byte(`{{define "shared"}}shared{{end}}`)},
			"templates/pages/first.html": {
				Data: []byte(`{{define "head"}}script-one{{end}}{{define "content"}}first {{template "shared" .}}{{end}}`),
			},
			"templates/pages/second.html": {Data: []byte(`{{define "content"}}second{{end}}`)},
		}
		pages, err := parseTemplates(assets, template.FuncMap{})
		require.NoError(t, err)

		var first, second bytes.Buffer
		require.NoError(t, pages["first"].ExecuteTemplate(&first, "base", nil))
		require.NoError(t, pages["second"].ExecuteTemplate(&second, "base", nil))
		assert.Equal(t, "script-one|first shared", first.String())
		assert.Equal(t, "|second", second.String())
	})

	t.Run("missing content fails startup", func(t *testing.T) {
		t.Parallel()

		assets := fstest.MapFS{
			"templates/layouts/base.html": {
				Data: []byte(`{{define "base"}}{{block "content" .}}{{end}}{{end}}`),
			},
			"templates/components/shared.html": {Data: []byte(`{{define "shared"}}shared{{end}}`)},
			"templates/pages/broken.html":      {Data: []byte(`{{define "head"}}script{{end}}`)},
		}
		_, err := parseTemplates(assets, template.FuncMap{})
		require.ErrorContains(t, err, "has no content block")
	})
}

// parseRenderedHTML parses rendered templates without depending on formatting.
func parseRenderedHTML(t *testing.T, source string) *html.Node {
	t.Helper()

	root, err := html.Parse(strings.NewReader(source))
	require.NoError(t, err)
	return root
}

// findElement returns the first element matching the tag and all requested attributes.
func findElement(root *html.Node, tag string, attrs map[string]string) *html.Node {
	if root.Type == html.ElementNode && root.Data == tag && matchesAttributes(root, attrs) {
		return root
	}
	for child := root.FirstChild; child != nil; child = child.NextSibling {
		if match := findElement(child, tag, attrs); match != nil {
			return match
		}
	}
	return nil
}

// matchesAttributes requires every requested attribute to be present with the supplied value.
func matchesAttributes(node *html.Node, attrs map[string]string) bool {
	for key, value := range attrs {
		found := false
		for _, attr := range node.Attr {
			if attr.Key == key && attr.Val == value {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// requireElement returns a matching element or fails with a focused diagnostic.
func requireElement(
	t *testing.T,
	root *html.Node,
	tag string,
	attrs map[string]string,
) *html.Node {
	t.Helper()

	node := findElement(root, tag, attrs)
	require.NotNil(
		t,
		node,
		"expected <%s> with attributes %v",
		tag,
		attrs,
	)
	return node
}

// hasAttribute reports presence independently of the attribute's value.
func hasAttribute(node *html.Node, key string) bool {
	for _, attr := range node.Attr {
		if attr.Key == key {
			return true
		}
	}
	return false
}

func TestFindElement(t *testing.T) {
	t.Parallel()

	t.Run("multiline and reordered attributes", func(t *testing.T) {
		t.Parallel()

		root := parseRenderedHTML(t, `<input checked
			value="Bearer &lt;secret&gt;"
			name="token">`)
		node := requireElement(
			t,
			root,
			"input",
			map[string]string{
				"name":  "token",
				"value": "Bearer <secret>",
			},
		)

		assert.True(t, hasAttribute(node, "checked"))
		assert.False(t, hasAttribute(node, "disabled"))
	})

	t.Run("attributes must belong to the same element", func(t *testing.T) {
		t.Parallel()

		root := parseRenderedHTML(t, `<input name="first"><input name="second" checked>`)
		actual := findElement(root, "input", map[string]string{"name": "first", "checked": ""})
		assert.Nil(t, actual)
	})

	t.Run("boolean attributes are checked by presence", func(t *testing.T) {
		t.Parallel()

		root := parseRenderedHTML(t, `<input name="first" checked="checked"><input name="second">`)
		selected := hasAttribute(
			requireElement(
				t,
				root,
				"input",
				map[string]string{"name": "first"},
			),
			"checked",
		)
		assert.True(t, selected)

		selected2 := hasAttribute(
			requireElement(
				t,
				root,
				"input",
				map[string]string{"name": "second"},
			),
			"checked",
		)
		assert.False(t, selected2)
	})
}

func TestPageNavigation(t *testing.T) {
	t.Parallel()

	t.Run("group receivers", func(t *testing.T) {
		t.Parallel()
		nav := pageNavigation(&layoutData{Page: "receivers", GroupID: "group"})
		assert.Equal(t, "receivers", nav)
	})

	t.Run("global receivers", func(t *testing.T) {
		t.Parallel()
		nav := pageNavigation(&layoutData{Page: "receivers", Global: true})
		assert.Equal(t, "global-receivers", nav)
	})

	t.Run("group secrets", func(t *testing.T) {
		t.Parallel()
		nav := pageNavigation(&layoutData{Page: "secrets", GroupID: "group"})
		assert.Equal(t, "secrets", nav)
	})

	t.Run("global secrets", func(t *testing.T) {
		t.Parallel()
		nav := pageNavigation(&layoutData{Page: "secrets", Global: true})
		assert.Equal(t, "global-secrets", nav)
	})

	t.Run("group tokens", func(t *testing.T) {
		t.Parallel()
		nav := pageNavigation(&tokenData{
			Page:      "api-tokens",
			GroupID:   "group",
			TokenKind: apitoken.Group,
		})
		assert.Equal(t, "group-tokens", nav)
	})

	t.Run("instance tokens", func(t *testing.T) {
		t.Parallel()
		nav := pageNavigation(&tokenData{Page: "api-tokens", TokenKind: apitoken.AllKinds})
		assert.Equal(t, "instance-tokens", nav)
	})

	t.Run("personal tokens", func(t *testing.T) {
		t.Parallel()
		nav := pageNavigation(&tokenData{Page: "api-tokens", TokenKind: apitoken.Personal})
		assert.Equal(t, "personal-tokens", nav)
	})
}

func TestFooter(t *testing.T) {
	t.Parallel()

	footer, err := template.ParseFS(web.Assets,
		"templates/components/footer.html",
		"templates/components/icons.html",
	)
	require.NoError(t, err)

	t.Run("release links to its tag and repository", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.NoError(t, footer.ExecuteTemplate(&out, "footer", layoutData{Version: "v0.32.0"}))
		assert.Contains(t, out.String(), `href="https://github.com/containeroo/echo/releases/tag/v0.32.0"`)
		assert.Contains(t, out.String(), `href="https://github.com/containeroo/echo"`)
		assert.Contains(t, out.String(), `aria-label="View Echo on GitHub"`)
	})

	t.Run("development build has no release link", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.NoError(t, footer.ExecuteTemplate(&out, "footer", layoutData{Version: "dev"}))
		assert.Contains(t, out.String(), "dev")
		assert.NotContains(t, out.String(), "/releases/tag/")
	})
}

func TestAdministrationNavigation(t *testing.T) {
	t.Parallel()
	p, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
	require.NoError(t, err)
	data := layoutData{User: "operator", Prefix: "/echo", ActiveNav: "groups"}
	var body bytes.Buffer
	header := p.templates["groups"]
	require.NoError(t, header.ExecuteTemplate(&body, "header", data))
	assert.NotContains(t, body.String(), "/admin/")
	assert.NotContains(t, body.String(), "/maintenance")
	assert.Contains(t, body.String(), "/echo/account/api-tokens")

	data.Admin = true
	body.Reset()
	require.NoError(t, header.ExecuteTemplate(&body, "header", data))
	root := parseRenderedHTML(t, body.String())
	nav := requireElement(t, root, "nav", map[string]string{"aria-label": "Administration"})
	requireElement(t, nav, "a", map[string]string{"href": "/echo/admin/groups", "aria-current": "page"})
	assert.NotContains(t, body.String(), "/admin/system")

	data.SystemDashboard = true
	body.Reset()
	require.NoError(t, header.ExecuteTemplate(&body, "header", data))
	assert.Contains(t, body.String(), "/echo/admin/system")
}
