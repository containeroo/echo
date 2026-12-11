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
	// Repository supplies the operations outside this fixture.
	apitoken.Repository
	// digest holds the fixture's opaque credential hash.
	digest []byte
	// principal defines the fixture token's permissions.
	principal apitoken.Principal
}

// AuthenticateToken supplies the authentication result for the presented digest.
func (f apiTokenFixture) AuthenticateToken(_ context.Context, digest []byte) (apitoken.Principal, error) {
	if string(digest) != string(f.digest) {
		return apitoken.Principal{}, apitoken.ErrCredentials
	}
	return f.principal, nil
}

// apiGroupFixture implements scoped authorization and directory reads for route checks.
type apiGroupFixture struct {
	// Repository supplies the operations outside this fixture.
	group.Repository
}

// GroupRole supplies the membership decision used by the route.
func (apiGroupFixture) GroupRole(ctx context.Context, _ string, id string) (group.Role, error) {
	p := apitoken.FromContext(ctx)
	if p.GroupID != id {
		return "", nil
	}
	if p.ReadOnly {
		return group.Viewer, nil
	}
	return group.Member, nil
}

// IsAdministrator supplies the administrator decision used by the caller.
func (apiGroupFixture) IsAdministrator(context.Context, string) (bool, error) {
	return false, nil
}

// Groups supplies the group list for the request under test.
func (apiGroupFixture) Groups(ctx context.Context, _ string) ([]group.Group, error) {
	return []group.Group{
		{
			ID:   apitoken.FromContext(ctx).GroupID,
			Name: "HQ",
			Role: group.Member,
		},
	}, nil
}

// Group returns the requested group from the fixture.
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
	// Operations supplies the operations outside this fixture.
	signal.Operations
}

// Signals supplies the monitored signals visible to the caller.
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

// Signal supplies the monitored signal requested by the handler.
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

// SaveSignal handles signal persistence for the request under test.
func (apiSignalFixture) SaveSignal(ctx context.Context, r signal.Record) (string, error) {
	if group.FromContext(ctx).GroupID != "hq" || r.Title != "Backup" {
		return "", group.ErrForbidden
	}
	return "created", nil
}

// SetSignalReceiverEnabled verifies the assignment request reached the correct group.
func (apiSignalFixture) SetSignalReceiverEnabled(ctx context.Context, id, receiver string, enabled bool) error {
	if group.FromContext(ctx).GroupID != "hq" || id != "permanent" || receiver != "receiver" || enabled {
		return group.ErrForbidden
	}
	return nil
}

// SaveReceiver handles receiver persistence for the request under test.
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
						GroupID:  "hq",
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
		assert.Contains(t, w.Body.String(), `"group_id":"hq"`)
		assert.Contains(t, w.Body.String(), `"id":"permanent"`)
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

// Handle records the exact method and path registered by the API.
func (i routeInventory) Handle(pattern string, handler http.Handler) {
	i[pattern] = handler
}

func TestOpenAPIRouteCoverage(t *testing.T) {
	t.Parallel()

	t.Run("registered and documented operations match", func(t *testing.T) {
		t.Parallel()

		inventory := make(routeInventory)
		registerAPIRoutes(inventory, Config{Identity: &auth.Service{}, Logger: slog.Default()})
		document, err := apidocs.Specification("")
		require.NoError(t, err)

		var spec struct {
			// Paths maps documented paths to their operations.
			Paths map[string]map[string]yaml.Node `yaml:"paths"`
		}
		require.NoError(t, yaml.Load(document, &spec))

		documented := make(map[string]struct{})
		for path, operations := range spec.Paths {
			for method := range operations {
				switch strings.ToUpper(method) {
				case http.MethodGet, http.MethodPut, http.MethodPost, http.MethodDelete, http.MethodOptions, http.MethodHead, http.MethodPatch, http.MethodTrace:
					documented[strings.ToUpper(method)+" /api/v1"+path] = struct{}{}
				}
			}
		}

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
}
