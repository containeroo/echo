package server

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apidocs "github.com/containeroo/echo/docs"
	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/http/auth"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"
)

// apiTokenFixture authenticates one fixture token without browser fallback.
type apiTokenFixture struct {
	apitoken.Repository
	digest    []byte
	principal apitoken.Principal
}

func (f apiTokenFixture) AuthenticateToken(_ context.Context, digest []byte) (apitoken.Principal, error) {
	if string(digest) != string(f.digest) {
		return apitoken.Principal{}, apitoken.ErrCredentials
	}
	return f.principal, nil
}

// apiGroupFixture implements scoped authorization and directory reads for route checks.
type apiGroupFixture struct {
	group.Repository
}

// apiGroupID is the canonical identity behind the HQ fixture's slug.
const apiGroupID = "550e8400-e29b-41d4-a716-446655440000"

func (f apiGroupFixture) GroupByPath(ctx context.Context, actor, identifier string) (group.Group, error) {
	rows, err := f.Groups(ctx, actor)
	if err != nil {
		return group.Group{}, err
	}
	for _, row := range rows {
		if identifier == row.ID || identifier == row.Slug {
			return row, nil
		}
	}
	return group.Group{}, group.ErrNotFound
}

func (apiGroupFixture) IsAdministrator(context.Context, string) (bool, error) {
	return false, nil
}

func (apiGroupFixture) Groups(ctx context.Context, _ string) ([]group.Group, error) {
	p := apitoken.FromContext(ctx)
	if p.GroupID != apiGroupID {
		return nil, nil
	}
	role := group.Member
	if p.ReadOnly {
		role = group.Viewer
	}
	return []group.Group{{ID: apiGroupID, Slug: "hq", Name: "HQ", Role: role}}, nil
}

func (f apiGroupFixture) Group(ctx context.Context, actor, id string) (group.Group, error) {
	rows, err := f.Groups(ctx, actor)
	if err != nil {
		return group.Group{}, err
	}
	for _, row := range rows {
		if row.ID == id {
			return row, nil
		}
	}
	return group.Group{}, group.ErrNotFound
}

// apiSignalFixture returns one safe signal and records the validated API write scope.
type apiSignalFixture struct {
	signal.Operations
}

func (apiSignalFixture) Signals(ctx context.Context) ([]signal.Record, error) {
	scope := group.FromContext(ctx)
	return []signal.Record{
		{
			ID:      "permanent",
			GroupID: scope.GroupID,
			Title:   "Backup",
			Status:  signal.Active,
		},
	}, nil
}

func (apiSignalFixture) Signal(ctx context.Context, id string) (signal.Record, error) {
	if id != "permanent" {
		return signal.Record{}, signal.ErrUnknown
	}
	return signal.Record{
		ID:      id,
		GroupID: group.FromContext(ctx).GroupID,
		Title:   "Backup",
		Status:  signal.Active,
	}, nil
}

// Ping accepts public signal reports for combined application route tests.
func (apiSignalFixture) Ping(context.Context, string, string) error { return nil }

func (apiSignalFixture) SaveSignal(ctx context.Context, r signal.SaveRequest) (string, error) {
	if group.FromContext(ctx).GroupID != apiGroupID || r.Title != "Backup" {
		return "", group.ErrForbidden
	}
	return "created", nil
}

// SetSignalReceiverEnabled verifies the assignment request reached the correct group.
func (apiSignalFixture) SetSignalReceiverEnabled(ctx context.Context, id, receiver string, enabled bool) error {
	if group.FromContext(ctx).GroupID != apiGroupID || id != "permanent" || receiver != "receiver" || enabled {
		return group.ErrForbidden
	}
	return nil
}

func (apiSignalFixture) SaveReceiver(context.Context, signal.Receiver) (string, error) {
	return "", signal.ErrInvalid
}

func TestAPIRoutes(t *testing.T) {
	t.Parallel()

	token, _, err := apitoken.Generate()
	require.NoError(t, err)

	setup := func(readOnly bool) http.Handler {
		mux := http.NewServeMux()
		registerAPIRoutes(
			mux,
			Config{
				Logger:   slog.Default(),
				Identity: &auth.Service{},
				Tokens: apiTokenFixture{
					digest: security.Digest(token),
					principal: apitoken.Principal{
						TokenID:  "id",
						Kind:     apitoken.Group,
						GroupID:  apiGroupID,
						ReadOnly: readOnly,
					},
				},
				Groups:  apiGroupFixture{},
				Signals: apiSignalFixture{},
			},
		)
		return mux
	}

	t.Run("scoped JSON resource", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest("GET", "/api/v1/groups/hq/signals/permanent", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		setup(false).ServeHTTP(w, r)

		assert.Equal(t, 200, w.Code)
		assert.Contains(t, w.Body.String(), `"group_id":"`+apiGroupID+`"`)
		assert.Contains(t, w.Body.String(), `"id":"permanent"`)
	})

	t.Run("UUID and slug return the same group without redirects", func(t *testing.T) {
		t.Parallel()

		for _, identifier := range []string{"hq", apiGroupID} {
			r := httptest.NewRequest(http.MethodGet, "/api/v1/groups/"+identifier, nil)
			r.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			setup(false).ServeHTTP(w, r)

			require.Equal(t, http.StatusOK, w.Code)
			assert.Empty(t, w.Header().Get("Location"))
			assert.JSONEq(t, `{"id":"`+apiGroupID+`","slug":"hq","name":"HQ","role":"member"}`, w.Body.String())
		}
	})

	t.Run("UUID signal read and write use canonical scope", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest(http.MethodGet, "/api/v1/groups/"+apiGroupID+"/signals/permanent", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		setup(false).ServeHTTP(w, r)
		require.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), `"group_id":"`+apiGroupID+`"`)

		r = httptest.NewRequest(http.MethodPost, "/api/v1/groups/"+apiGroupID+"/signals", strings.NewReader(`{"title":"Backup","every":"24h"}`))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		w = httptest.NewRecorder()
		setup(false).ServeHTTP(w, r)
		assert.Equal(t, http.StatusCreated, w.Code)
	})

	t.Run("cross group request forbidden", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest("GET", "/api/v1/groups/other/signals", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		setup(false).ServeHTTP(w, r)

		assert.Equal(t, 403, w.Code)
	})

	t.Run("bearer write without Origin", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest(
			"POST",
			"/api/v1/groups/hq/signals",
			strings.NewReader(`{"title":"Backup","every":"24h"}`),
		)
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		setup(false).ServeHTTP(w, r)

		assert.Equal(t, 201, w.Code)
		assert.Contains(t, w.Body.String(), `"id":"created"`)
	})

	t.Run("read only write forbidden", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest("POST", "/api/v1/groups/hq/signals", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		setup(true).ServeHTTP(w, r)

		assert.Equal(t, 403, w.Code)
	})

	t.Run("assignment mute requires write access", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest("PUT", "/api/v1/groups/hq/signals/permanent/receivers/receiver", strings.NewReader(`{"enabled":false}`))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		setup(true).ServeHTTP(w, r)
		assert.Equal(t, 403, w.Code)
	})

	t.Run("assignment mute uses group scope", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest("PUT", "/api/v1/groups/hq/signals/permanent/receivers/receiver", strings.NewReader(`{"enabled":false}`))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		setup(false).ServeHTTP(w, r)
		assert.Equal(t, 204, w.Code)
	})

	t.Run("invalid bearer JSON challenge", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest("GET", "/api/v1/groups", nil)
		r.Header.Set("Authorization", "Bearer invalid")
		w := httptest.NewRecorder()
		setup(false).ServeHTTP(w, r)

		assert.Equal(t, 401, w.Code)
		assert.Contains(t, w.Header().Get("WWW-Authenticate"), "Bearer")
	})

	t.Run("every API route authenticates before authorizing", func(t *testing.T) {
		t.Parallel()

		inventory := make(routeInventory)
		registerAPIRoutes(inventory, Config{Identity: &auth.Service{}, Logger: slog.Default()})
		require.NotEmpty(t, inventory)
		for pattern, handler := range inventory {
			method, path, ok := strings.Cut(pattern, " ")
			require.True(t, ok)
			r := httptest.NewRequest(method, path, nil)
			r.Header.Set("Authorization", "Bearer invalid")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			assert.Equal(t, http.StatusUnauthorized, w.Code, pattern)
			assert.Contains(t, w.Header().Get("WWW-Authenticate"), "Bearer", pattern)
		}
	})

	t.Run("group token cannot enter instance administration", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest(http.MethodGet, "/api/v1/admin/groups", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		setup(false).ServeHTTP(w, r)
		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("unsupported method returns standard 405", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		setup(false).ServeHTTP(w, httptest.NewRequest("PATCH", "/api/v1/groups/hq/signals/permanent", nil))

		assert.Equal(t, 405, w.Code)
		assert.Equal(t, "DELETE, GET, HEAD, PUT", w.Header().Get("Allow"))
		assert.Equal(t, "text/plain; charset=utf-8", w.Header().Get("Content-Type"))
		assert.Equal(t, "Method Not Allowed\n", w.Body.String())
	})

	t.Run("token issuance absent from API", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		setup(false).ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/admin/api-tokens", nil))

		assert.Equal(t, 404, w.Code)
		assert.Equal(t, "text/plain; charset=utf-8", w.Header().Get("Content-Type"))
	})
}

// routeInventory captures registrations from the production API route builder.
type routeInventory map[string]http.Handler

func (i routeInventory) Handle(pattern string, handler http.Handler) {
	i[pattern] = handler
}

func TestOpenAPIRouteCoverage(t *testing.T) {
	t.Parallel()

	t.Run("registered and documented operations match", func(t *testing.T) {
		t.Parallel()

		inventory := make(routeInventory)
		registerAPIRoutes(inventory, Config{Identity: &auth.Service{}, Logger: slog.Default()})
		documented := documentedAPIRoutes(t)

		require.NotEmpty(t, documented)
		for pattern := range inventory {
			assert.Contains(
				t,
				documented,
				pattern,
				"registered API operation missing from OpenAPI",
			)
		}
		for pattern := range documented {
			assert.Contains(
				t,
				inventory,
				pattern,
				"documented API operation is not registered",
			)
		}
	})

	t.Run("every group path uses the shared slug or UUID parameter", func(t *testing.T) {
		t.Parallel()

		document, err := apidocs.Specification("")
		require.NoError(t, err)
		var spec struct {
			Paths      map[string]map[string]openAPIGroupOperation `yaml:"paths"`
			Components struct {
				Parameters map[string]struct {
					Name     string `yaml:"name"`
					In       string `yaml:"in"`
					Required bool   `yaml:"required"`
					Example  string `yaml:"example"`
				} `yaml:"parameters"`
				Schemas map[string]struct {
					Required []string `yaml:"required"`
				} `yaml:"schemas"`
			} `yaml:"components"`
		}
		require.NoError(t, yaml.Load(document, &spec))
		parameter := spec.Components.Parameters["GroupIdentifier"]
		assert.Equal(t, "group", parameter.Name)
		assert.Equal(t, "path", parameter.In)
		assert.True(t, parameter.Required)
		assert.Equal(t, "hq", parameter.Example)
		assert.Contains(t, spec.Components.Schemas["Group"].Required, "slug")

		assertOpenAPIGroupReferences(t, spec.Paths)
	})
}

// documentedAPIRoutes extracts only HTTP operations from the OpenAPI path items.
func documentedAPIRoutes(t *testing.T) map[string]struct{} {
	t.Helper()

	document, err := apidocs.Specification("")
	require.NoError(t, err)
	var spec struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	require.NoError(t, yaml.Load(document, &spec))

	documented := make(map[string]struct{})
	for path, operations := range spec.Paths {
		for method := range operations {
			method = strings.ToUpper(method)
			switch method {
			case http.MethodGet, http.MethodPut, http.MethodPost, http.MethodDelete, http.MethodOptions, http.MethodHead, http.MethodPatch, http.MethodTrace:
				documented[method+" /api/v1"+path] = struct{}{}
			}
		}
	}
	return documented
}

// openAPIGroupOperation contains the parameter references declared by one path operation.
type openAPIGroupOperation struct {
	// Parameters lists the operation's declared parameter references.
	Parameters []struct {
		// Ref identifies a reusable OpenAPI component.
		Ref string `yaml:"$ref"`
	} `yaml:"parameters"`
}

// assertOpenAPIGroupReferences checks that every group-scoped operation uses the shared parameter.
func assertOpenAPIGroupReferences(t *testing.T, paths map[string]map[string]openAPIGroupOperation) {
	t.Helper()

	for path, operations := range paths {
		if !strings.Contains(path, "{group}") {
			continue
		}
		for method, operation := range operations {
			var refs []string
			for _, p := range operation.Parameters {
				refs = append(refs, p.Ref)
			}
			assert.Contains(t, refs, "#/components/parameters/GroupIdentifier", "%s %s", method, path)
		}
	}
}
