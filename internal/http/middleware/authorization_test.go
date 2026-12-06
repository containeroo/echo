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

type permissionRepo struct {
	group.Repository
	role  group.Role
	admin bool
}

func (p permissionRepo) GroupRole(context.Context, string, string) (group.Role, error) {
	return p.role, nil
}
func (p permissionRepo) IsAdministrator(context.Context, string) (bool, error) {
	return p.admin, nil
}
func problemResponse(
	_ *http.Request,
	w http.ResponseWriter,
	status int,
	message string,
) {
	http.Error(w, message, status)
}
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
