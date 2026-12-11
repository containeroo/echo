package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/echo/internal/accounts"
	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/http/auth"
	"github.com/containeroo/echo/internal/http/endpoint"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/security"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// accessAccounts supplies a verified local session for access-policy tests.
type accessAccounts struct {
	// Repository supplies the operations outside this fixture.
	auth.Repository
}

// SetupRequired supplies the installation state used by authentication.
func (accessAccounts) SetupRequired(context.Context) (bool, error) { return false, nil }

// LookupSession supplies the account attached to the test session.
func (accessAccounts) LookupSession(context.Context, string) (accounts.User, error) {
	return accounts.User{Name: "alice", Local: true}, nil
}

// AccountProfile supplies the profile for the authenticated test account.
func (accessAccounts) AccountProfile(context.Context, string) (accounts.Profile, error) {
	return accounts.Profile{}, nil
}

// accessGroups checks that authorization receives the authenticated user, not an anonymous identity.
type accessGroups struct {
	// Repository supplies the operations outside this fixture.
	group.Repository
	// t reports assertion failures from the authorization stub.
	t *testing.T
	// role selects the access level returned for the group.
	role group.Role
	// admin controls the administrator lookup result.
	admin bool
}

// IsAdministrator supplies the administrator decision used by the caller.
func (g accessGroups) IsAdministrator(_ context.Context, actor string) (bool, error) {
	g.t.Helper()
	require.Equal(g.t, "alice", actor)
	return g.admin, nil
}

// GroupByPath supplies the group for a browser route authorization check.
func (g accessGroups) GroupByPath(_ context.Context, actor, path string) (group.Group, error) {
	g.t.Helper()
	require.Equal(g.t, "alice", actor)
	require.Contains(g.t, []string{"hq", "group-id"}, path)
	return group.Group{
		ID:   "group-id",
		Slug: "hq",
		Role: g.role,
	}, nil
}

// accessConfig supplies real browser authentication and page rendering with a controlled permission repository.
func accessConfig(t *testing.T, role group.Role, admin bool) Config {
	t.Helper()
	logger := slog.Default()
	identity, err := auth.New(t.Context(), auth.Config{
		Mode:            appkitauth.ModeLocal,
		Logger:          logger,
		PublicURL:       "http://example.org",
		SessionLifetime: time.Hour,
	}, accessAccounts{})
	require.NoError(t, err)
	pages, err := endpoint.NewPages(testPagesConfig(t, "", logger, "http://example.org"))
	require.NoError(t, err)
	return Config{
		Identity: identity,
		Pages:    pages,
		Logger:   logger,
		Groups: accessGroups{
			t:     t,
			role:  role,
			admin: admin,
		},
	}
}

// authenticatedAccessRequest attaches a disposable opaque session accepted by the fixture repository.
func authenticatedAccessRequest(t *testing.T, path string) *http.Request {
	t.Helper()
	token, err := security.Generate()
	require.NoError(t, err)
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.AddCookie(&http.Cookie{Name: "echo_session", Value: token})
	return r
}

func TestBrowserAccess(t *testing.T) {
	t.Parallel()

	t.Run("authentication precedes authorization on every protected route", func(t *testing.T) {
		t.Parallel()
		cfg := accessConfig(t, group.Manager, true)
		cfg.Tokens = apiTokenFixture{}
		inventory := make(routeInventory)
		registerProtectedRoutes(inventory, cfg)
		require.NotEmpty(t, inventory)
		for pattern, handler := range inventory {
			method, path, ok := strings.Cut(pattern, " ")
			require.True(t, ok)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(method, path, nil))
			assert.Equal(t, http.StatusSeeOther, w.Code, pattern)
			assert.Equal(t, "/login", w.Header().Get("Location"), pattern)
		}
	})

	t.Run("administrator preserves unscoped context", func(t *testing.T) {
		t.Parallel()
		access := newBrowserAccess(accessConfig(t, group.Manager, true))
		handler := access.administrator(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, ok := auth.CurrentUser(r)
			require.True(t, ok)
			assert.Equal(t, "alice", user.Name)
			assert.Equal(t, group.Scope{}, group.FromContext(r.Context()))
			w.WriteHeader(http.StatusNoContent)
		}))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, authenticatedAccessRequest(t, "/admin/users"))
		assert.Equal(t, http.StatusNoContent, w.Code)
	})

	t.Run("global administrator receives global scope", func(t *testing.T) {
		t.Parallel()
		access := newBrowserAccess(accessConfig(t, group.Manager, true))
		handler := access.global(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, group.Scope{Actor: "alice", Global: true}, group.FromContext(r.Context()))
			w.WriteHeader(http.StatusNoContent)
		}))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, authenticatedAccessRequest(t, "/admin/receivers"))
		assert.Equal(t, http.StatusNoContent, w.Code)
	})

	t.Run("manager cannot enter instance administration", func(t *testing.T) {
		t.Parallel()
		access := newBrowserAccess(accessConfig(t, group.Manager, false))
		handler := access.administrator(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("unexpected administration access") }))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, authenticatedAccessRequest(t, "/admin/users"))
		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("member receives resolved group scope", func(t *testing.T) {
		t.Parallel()
		access := newBrowserAccess(accessConfig(t, group.Member, false))
		handler := access.scoped(group.Member, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, group.Scope{
				Actor:     "alice",
				GroupID:   "group-id",
				GroupSlug: "hq",
			}, group.FromContext(r.Context()))
			w.WriteHeader(http.StatusNoContent)
		}))
		r := authenticatedAccessRequest(t, "/groups/hq/signals/new")
		r.SetPathValue("group", "hq")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		assert.Equal(t, http.StatusNoContent, w.Code)
	})

	t.Run("viewer cannot enter member handler", func(t *testing.T) {
		t.Parallel()
		access := newBrowserAccess(accessConfig(t, group.Viewer, false))
		handler := access.scoped(group.Member, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("unexpected write access") }))
		r := authenticatedAccessRequest(t, "/groups/hq/signals/new")
		r.SetPathValue("group", "hq")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("legacy group URL redirects after authorization", func(t *testing.T) {
		t.Parallel()
		access := newBrowserAccess(accessConfig(t, group.Member, false))
		handler := access.scoped(group.Viewer, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("expected canonical redirect") }))
		r := authenticatedAccessRequest(t, "/groups/group-id/signals?keep=1")
		r.SetPathValue("group", "group-id")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		assert.Equal(t, http.StatusSeeOther, w.Code)
		assert.Equal(t, "/groups/hq/signals?keep=1", w.Header().Get("Location"))
	})

	t.Run("aggregate scope uses verified user", func(t *testing.T) {
		t.Parallel()
		access := newBrowserAccess(accessConfig(t, group.Viewer, false))
		handler := access.allGroups(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, group.Scope{Actor: "alice"}, group.FromContext(r.Context()))
			w.WriteHeader(http.StatusNoContent)
		}))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, authenticatedAccessRequest(t, "/history"))
		assert.Equal(t, http.StatusNoContent, w.Code)
	})
}

func TestEnvironmentPolicyRoute(t *testing.T) {
	t.Parallel()

	const path = "/api/secrets/environment-policy"

	t.Run("administrator receives only the authoritative policy", func(t *testing.T) {
		t.Parallel()

		mux := http.NewServeMux()
		registerProtectedRoutes(mux, accessConfig(t, group.Manager, true))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, authenticatedAccessRequest(t, path))

		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "application/json", w.Header().Get("Content-Type"))
		assert.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
		assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))

		expected, err := json.Marshal(secret.EnvironmentBindingPolicy())
		require.NoError(t, err)
		assert.JSONEq(t, string(expected), w.Body.String())
	})

	t.Run("group manager cannot read administrator policy", func(t *testing.T) {
		t.Parallel()

		mux := http.NewServeMux()
		registerProtectedRoutes(mux, accessConfig(t, group.Manager, false))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, authenticatedAccessRequest(t, path))

		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.NotContains(t, w.Body.String(), "reserved_names")
	})
}
