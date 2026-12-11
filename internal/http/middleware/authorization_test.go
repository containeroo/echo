package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/http/auth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// permissionRepo supplies group membership and administrator decisions to the middleware.
type permissionRepo struct {
	// Repository supplies the operations outside this fixture.
	group.Repository
	// role selects the access level returned for the group.
	role group.Role
	// admin controls the administrator lookup result.
	admin bool
	// selected supplies the group resolved by the path lookup.
	selected group.Group
}

// GroupRole supplies the membership decision used by the route.
func (p permissionRepo) GroupRole(context.Context, string, string) (group.Role, error) {
	return p.role, nil
}

// GroupByPath supplies the group for a browser route authorization check.
func (p permissionRepo) GroupByPath(_ context.Context, _ string, id string) (group.Group, error) {
	if p.selected.ID != "" {
		if id == p.selected.ID || id == p.selected.Slug {
			return p.selected, nil
		}
		return group.Group{}, group.ErrNotFound
	}
	return group.Group{ID: id, Role: p.role}, nil
}

// IsAdministrator supplies the administrator decision used by the caller.
func (p permissionRepo) IsAdministrator(context.Context, string) (bool, error) {
	return p.admin, nil
}

// problemResponse writes authorization errors for middleware assertions.
func problemResponse(
	_ *http.Request,
	w http.ResponseWriter,
	status int,
	message string,
) {
	http.Error(w, message, status)
}

// requestWithActor builds a request with an authenticated test account.
func requestWithActor(t *testing.T) *http.Request {
	t.Helper()

	r := httptest.NewRequest(http.MethodGet, "/groups/one/signals", nil)
	r.SetPathValue("group", "one")
	return auth.WithUser(r, auth.User{Name: "alice"})
}

func TestGroupScope(t *testing.T) {
	t.Parallel()

	t.Run("viewer cannot enter write handler", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		handler := GroupScope(permissionRepo{role: group.Viewer}, problemResponse)(group.Member, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			assert.Fail(t, "write handler reached")
		}))
		handler.ServeHTTP(w, requestWithActor(t))

		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("member receives verified group scope", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		handler := GroupScope(permissionRepo{role: group.Member}, problemResponse)(group.Member, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.Equal(t, group.Scope{Actor: "alice", GroupID: "one"}, group.FromContext(r.Context()))

			w.WriteHeader(http.StatusNoContent)
		}))
		handler.ServeHTTP(w, requestWithActor(t))

		assert.Equal(t, http.StatusNoContent, w.Code)
	})

	t.Run("missing repository fails closed", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		handler := GroupScope(nil, problemResponse)(group.Viewer, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			assert.Fail(t, "handler reached")
		}))
		handler.ServeHTTP(w, requestWithActor(t))

		assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	})
}

func TestGlobalScope(t *testing.T) {
	t.Parallel()

	t.Run("group manager cannot manage global receivers", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		handler := GlobalScope(permissionRepo{role: group.Manager}, problemResponse)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			assert.Fail(t, "global handler reached")
		}))
		handler.ServeHTTP(w, requestWithActor(t))

		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("administrator receives global scope", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		handler := GlobalScope(permissionRepo{admin: true}, problemResponse)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, group.Scope{Actor: "alice", Global: true}, group.FromContext(r.Context()))

			w.WriteHeader(http.StatusNoContent)
		}))
		handler.ServeHTTP(w, requestWithActor(t))

		assert.Equal(t, http.StatusNoContent, w.Code)
	})
}

func TestGroupSlugScope(t *testing.T) {
	t.Parallel()
	selected := group.Group{
		ID:   "3bd0b52b-c198-425a-ba1c-3606c75d7e6e",
		Slug: "hq",
		Role: group.Manager,
	}
	handler := GroupScope(permissionRepo{selected: selected}, problemResponse)(group.Member, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, group.Scope{
			Actor:     "alice",
			GroupID:   selected.ID,
			GroupSlug: "hq",
		}, group.FromContext(r.Context()))
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Run("slug resolves immutable scope", func(t *testing.T) {
		t.Parallel()
		r := requestWithActor(t)
		r.SetPathValue("group", "hq")
		r.URL.Path = "/groups/hq/signals"
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		assert.Equal(t, http.StatusNoContent, w.Code)
	})
	t.Run("legacy bookmark preserves edit query", func(t *testing.T) {
		t.Parallel()
		r := auth.WithUser(httptest.NewRequest(http.MethodGet, "/groups/"+selected.ID+"/signals/configure?edit=signal", nil), auth.User{Name: "alice"})
		r.SetPathValue("group", selected.ID)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		assert.Equal(t, http.StatusSeeOther, w.Code)
		assert.Equal(t, "/groups/hq/signals/configure?edit=signal", w.Header().Get("Location"))
		assert.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
	})
	t.Run("legacy post executes once without redirecting the mutation", func(t *testing.T) {
		t.Parallel()
		r := requestWithActor(t)
		r.Method = http.MethodPost
		r.SetPathValue("group", selected.ID)
		r.URL.Path = "/groups/" + selected.ID + "/signals"
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		assert.Equal(t, http.StatusNoContent, w.Code)
	})
	t.Run("unknown slug is not redirected", func(t *testing.T) {
		t.Parallel()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, requestWithActor(t))
		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.Empty(t, w.Header().Get("Location"))
	})
	t.Run("insufficient role cannot discover canonical slug", func(t *testing.T) {
		t.Parallel()
		viewer := selected
		viewer.Role = group.Viewer
		restricted := GroupScope(permissionRepo{selected: viewer}, problemResponse)(group.Manager, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("unexpected access") }))
		r := requestWithActor(t)
		r.SetPathValue("group", selected.ID)
		r.URL.Path = "/groups/" + selected.ID + "/settings"
		w := httptest.NewRecorder()
		restricted.ServeHTTP(w, r)
		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.Empty(t, w.Header().Get("Location"))
	})
}
