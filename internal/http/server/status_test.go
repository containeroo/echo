package server

import (
	"context"
	"encoding/base64"
	"encoding/xml"
	"html"
	"log/slog"
	"net/http/httptest"
	"testing"

	"github.com/containeroo/echo/internal/role"
	"github.com/containeroo/echo/internal/status"
	"github.com/containeroo/echo/web/static/assets"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// publishedKey identifies the only published fixture.
const publishedKey = "ba03be5f-641f-4c67-856e-69deef304021"

// publishedFixture supplies escaped content for each public route.
type publishedFixture struct{}

// Lookup returns measurements only for historical requests.
func (publishedFixture) Lookup(_ context.Context, key string, availability bool) (status.Summary, error) {
	if key != publishedKey {
		return status.Summary{}, status.ErrNotFound
	}
	item := status.Summary{Key: key, Label: `Backup <script> & "db"`, State: "active"}
	if availability {
		percent := 99.98
		item.Availability = &percent
	}
	return item, nil
}

// Group returns one listed signal.
func (p publishedFixture) Group(ctx context.Context, key string) ([]status.Summary, error) {
	item, err := p.Lookup(ctx, key, false)
	return []status.Summary{item}, err
}

func TestStatusRequiresExplicitRole(t *testing.T) {
	t.Parallel()

	handlers := New(Config{
		Roles:  role.Set{role.Ingestion},
		Status: publishedFixture{},
		Logger: slog.Default(),
	})
	assert.Nil(t, handlers.Status)
	assert.NotNil(t, handlers.Ingestion)
}

func TestStatusListener(t *testing.T) {
	t.Parallel()
	config := Config{Roles: role.Set{role.Status}, Status: publishedFixture{}, Logger: slog.Default(), RoutePrefix: "/echo"}
	handlers := New(config)
	require.Nil(t, handlers.Application)
	require.Nil(t, handlers.Ingestion)
	require.NotNil(t, handlers.Status)
	request := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handlers.Status.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w
	}

	t.Run("only public GET routes under the prefix", func(t *testing.T) {
		t.Parallel()
		for _, path := range []string{"/echo/healthz", "/echo/metrics", "/echo/readyz", "/echo/ping/" + publishedKey, "/echo/api/v1/signals", "/echo/login", "/signals/" + publishedKey, "/echo/signals/bad", "/echo/signals/00000000-0000-0000-0000-000000000000", "/echo/badges/" + publishedKey + "/unknown.svg"} {
			assert.Equal(t, 404, request("GET", path).Code, path)
		}
		assert.Equal(t, 405, request("POST", "/echo/signals/"+publishedKey).Code)
	})

	t.Run("escaped status badge", func(t *testing.T) {
		t.Parallel()
		w := request("GET", "/echo/badges/"+publishedKey+"/status.svg")
		require.Equal(t, 200, w.Code)
		assert.Contains(t, w.Header().Get("Content-Type"), "image/svg+xml")
		assert.Contains(t, w.Header().Get("Cache-Control"), "max-age=15")
		assert.Equal(t, "no-referrer", w.Header().Get("Referrer-Policy"))
		assert.NotContains(t, w.Body.String(), "<script>")
		var root struct {
			Name string `xml:"aria-label,attr"`
		}
		require.NoError(t, xml.Unmarshal(w.Body.Bytes(), &root))
		assert.Equal(t, `Backup <script> & "db": active`, root.Name)
	})

	t.Run("availability badge", func(t *testing.T) {
		t.Parallel()
		w := request("GET", "/echo/badges/"+publishedKey+"/availability.svg")
		require.Equal(t, 200, w.Code)
		assert.Contains(t, w.Body.String(), "99.98%")
	})

	t.Run("public pages", func(t *testing.T) {
		t.Parallel()
		favicon := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(assets.Icon))
		w := request("GET", "/echo/groups/"+publishedKey)
		require.Equal(t, 200, w.Code)
		assert.Contains(t, w.Body.String(), "../signals/"+publishedKey)
		assert.Contains(t, w.Body.String(), "<title id=\"title\">Echo</title>")
		assert.Contains(t, html.UnescapeString(w.Body.String()), favicon)
		assert.Contains(t, w.Header().Get("Content-Security-Policy"), "img-src data:")
		assert.Contains(t, w.Body.String(), "1 signal</small>")
		assert.NotContains(t, w.Body.String(), "<script>")
		w = request("GET", "/echo/signals/"+publishedKey)
		require.Equal(t, 200, w.Code)
		assert.NotContains(t, w.Body.String(), publishedKey)
		assert.Contains(t, w.Body.String(), `<progress aria-label="Availability" max="100" value="99.98">`)
		assert.Contains(t, w.Body.String(), "<title id=\"title\">Echo</title>")
		assert.Contains(t, html.UnescapeString(w.Body.String()), favicon)
		assert.Contains(t, w.Header().Get("Content-Security-Policy"), "img-src data:")
		assert.Contains(t, w.Body.String(), "99.98%")
	})
}
