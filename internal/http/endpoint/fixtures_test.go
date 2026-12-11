package endpoint

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/icon"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/templates"
	"github.com/containeroo/echo/web"
	themes "github.com/containeroo/themekit"
	"github.com/stretchr/testify/require"
)

// testIconCatalog loads the embedded icons for receiver validation.
func testIconCatalog(t *testing.T) *icon.Catalog {
	t.Helper()
	catalog, err := icon.Load("")
	require.NoError(t, err)
	return catalog
}

// testPagesConfig assembles page dependencies with the requested routing prefix.
func testPagesConfig(t *testing.T, prefix string, logger *slog.Logger, publicURL string) PagesConfig {
	t.Helper()
	palettes, err := themes.Load(themes.Files, "")
	require.NoError(t, err)
	presets, err := templates.Load(nil)
	require.NoError(t, err)
	return PagesConfig{
		Assets:    web.Assets,
		Prefix:    prefix,
		PublicURL: publicURL,
		Mode:      appkitauth.ModeLocal,
		Logger:    logger,
		Store:     pageResources{},
		Groups:    pageResources{},
		Secrets:   pageResources{},
		Themes:    palettes,
		Presets:   presets,
		Icons:     testIconCatalog(t),
		Version:   "test",
	}
}

// pageResources supplies an empty, explicit preference and resource directory for template tests.
type pageResources struct{}

// Theme selects the default theme for page rendering tests.
func (pageResources) Theme(context.Context, string) (string, error) { return "", nil }

// SaveTheme accepts theme updates during page rendering tests.
func (pageResources) SaveTheme(context.Context, string, string) error { return nil }

// Groups supplies the group list for the request under test.
func (pageResources) Groups(context.Context, string) ([]group.Group, error) { return nil, nil }

// IsAdministrator supplies the administrator decision used by the caller.
func (pageResources) IsAdministrator(context.Context, string) (bool, error) { return false, nil }

// Secrets supplies credential metadata for the request under test.
func (pageResources) Secrets(context.Context) ([]secret.Entry, error) { return nil, nil }

// SecretMetadata supplies the requested credential's public metadata.
func (pageResources) SecretMetadata(context.Context, string) (secret.Entry, error) {
	return secret.Entry{}, secret.ErrUnavailable
}

// apiResourceRequest builds a request with an authenticated browser principal and group scope.
func apiResourceRequest(method, body, pathKey, pathValue string) *http.Request {
	r := httptest.NewRequest(method, "/", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if pathKey != "" {
		r.SetPathValue(pathKey, pathValue)
	}
	ctx := apitoken.WithPrincipal(r.Context(), apitoken.Principal{Username: "alice"})
	ctx = group.WithScope(ctx, group.Scope{Actor: "alice", GroupID: "group-id"})
	return r.WithContext(ctx)
}
