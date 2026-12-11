package middleware

import (
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/http/auth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// principalFunc adapts authentication fixtures to the principal contract.
type principalFunc func(*http.Request) (apitoken.Principal, error)

func (f principalFunc) Authenticate(r *http.Request) (apitoken.Principal, error) {
	return f(r)
}

func TestAuthenticateAPI(t *testing.T) {
	t.Parallel()

	t.Run("invalid bearer does not fall back", func(t *testing.T) {
		t.Parallel()

		called := false
		first := principalFunc(func(*http.Request) (apitoken.Principal, error) {
			return apitoken.Principal{}, apitoken.ErrCredentials
		})
		second := principalFunc(func(*http.Request) (apitoken.Principal, error) {
			called = true
			return apitoken.Principal{Username: "admin"}, nil
		})
		h := AuthenticateAPI(slog.Default(), "https://echo.example", first, second)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			assert.Fail(t, "unexpected handler")
		}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/groups", nil))

		assert.Equal(t, 401, w.Code)
		assert.Contains(t, w.Header().Get("WWW-Authenticate"), "Bearer")
		assert.False(t, called)
	})

	t.Run("absent bearer allows browser reads", func(t *testing.T) {
		t.Parallel()

		first := principalFunc(func(*http.Request) (apitoken.Principal, error) {
			return apitoken.Principal{}, appkitauth.ErrUnauthenticated
		})
		browser := principalFunc(func(*http.Request) (apitoken.Principal, error) {
			return apitoken.Principal{Username: "alice"}, nil
		})
		h := AuthenticateAPI(slog.Default(), "https://echo.example", first, browser)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "alice", apitoken.FromContext(r.Context()).Username)

			w.WriteHeader(204)
		}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/groups", nil))

		assert.Equal(t, 204, w.Code)
	})

	t.Run("browser writes require same origin", func(t *testing.T) {
		t.Parallel()

		browser := principalFunc(func(*http.Request) (apitoken.Principal, error) {
			return apitoken.Principal{Username: "alice"}, nil
		})
		h := AuthenticateAPI(slog.Default(), "https://echo.example", browser)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(204)
		}))
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/v1/groups", nil)
		r.Header.Set("Origin", "https://other.example")
		h.ServeHTTP(w, r)

		assert.Equal(t, 403, w.Code)

		w = httptest.NewRecorder()
		r.Header.Set("Origin", "https://echo.example")
		h.ServeHTTP(w, r)

		assert.Equal(t, 204, w.Code)
	})

	t.Run("machine writes do not require browser origin", func(t *testing.T) {
		t.Parallel()

		p := apitoken.Principal{
			TokenID: "token",
			Kind:    apitoken.Group,
			GroupID: "550e8400-e29b-41d4-a716-446655440000",
		}
		machine := principalFunc(func(*http.Request) (apitoken.Principal, error) {
			return p, nil
		})
		h := AuthenticateAPI(slog.Default(), "https://echo.example", machine)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.Equal(t, p, apitoken.FromContext(r.Context()))

			w.WriteHeader(204)
		}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/groups/hq/signals", nil))

		assert.Equal(t, 204, w.Code)
	})

	t.Run("read only token cannot write", func(t *testing.T) {
		t.Parallel()

		machine := principalFunc(func(*http.Request) (apitoken.Principal, error) {
			return apitoken.Principal{
				TokenID:  "token",
				Kind:     apitoken.Instance,
				ReadOnly: true,
			}, nil
		})
		h := AuthenticateAPI(slog.Default(), "https://echo.example", machine)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			assert.Fail(t, "unexpected write")
		}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("DELETE", "/api/v1/admin/groups/hq", nil))

		assert.Equal(t, 403, w.Code)
	})

	t.Run("all credentials absent", func(t *testing.T) {
		t.Parallel()

		absent := principalFunc(func(*http.Request) (apitoken.Principal, error) {
			return apitoken.Principal{}, appkitauth.ErrUnauthenticated
		})
		h := AuthenticateAPI(slog.Default(), "https://echo.example", absent, absent)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			assert.Fail(t, "unexpected handler")
		}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/groups", nil))

		assert.Equal(t, http.StatusUnauthorized, w.Code)
		assert.Contains(t, w.Header().Get("WWW-Authenticate"), "Bearer")
	})

	t.Run("forbidden account does not fall back", func(t *testing.T) {
		t.Parallel()

		first := principalFunc(func(*http.Request) (apitoken.Principal, error) {
			return apitoken.Principal{}, appkitauth.ErrForbidden
		})
		second := principalFunc(func(*http.Request) (apitoken.Principal, error) {
			assert.Fail(t, "fallback attempted")
			return apitoken.Principal{}, nil
		})
		h := AuthenticateAPI(slog.Default(), "https://echo.example", first, second)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			assert.Fail(t, "unexpected handler")
		}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/groups", nil))

		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("unexpected failure does not fall back", func(t *testing.T) {
		t.Parallel()

		first := principalFunc(func(*http.Request) (apitoken.Principal, error) {
			return apitoken.Principal{}, errors.New("private failure")
		})
		next := principalFunc(func(*http.Request) (apitoken.Principal, error) {
			assert.Fail(t, "fallback attempted")
			return apitoken.Principal{}, nil
		})
		h := AuthenticateAPI(slog.Default(), "https://echo.example", first, next)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			assert.Fail(t, "unexpected handler")
		}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/groups", nil))

		assert.Equal(t, 500, w.Code)
		assert.NotContains(t, w.Body.String(), "private failure")
	})
}

func TestPrincipalAuthorization(t *testing.T) {
	t.Parallel()

	t.Run("personal admin token cannot enter instance routes", func(t *testing.T) {
		t.Parallel()

		p := apitoken.Principal{
			Kind:     apitoken.Personal,
			TokenID:  "personal",
			Username: "admin",
		}
		r := httptest.NewRequest("GET", "/api/v1/admin/groups", nil)
		r = r.WithContext(apitoken.WithPrincipal(r.Context(), p))
		w := httptest.NewRecorder()
		RequireInstanceAPI(permissionRepo{admin: true})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			assert.Fail(t, "unexpected instance access")
		})).ServeHTTP(w, r)

		assert.Equal(t, 403, w.Code)
	})

	t.Run("group scope attached without synthetic user", func(t *testing.T) {
		t.Parallel()

		p := apitoken.Principal{
			Kind:    apitoken.Group,
			TokenID: "token",
			GroupID: "hq",
		}
		r := httptest.NewRequest("GET", "/api/v1/groups/hq/signals", nil)
		r.SetPathValue("group", "hq")
		r = r.WithContext(apitoken.WithPrincipal(r.Context(), p))
		w := httptest.NewRecorder()
		RequireGroupAPI(permissionRepo{selected: group.Group{ID: p.GroupID, Slug: "hq", Role: group.Member}}, group.Viewer)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, group.Scope{GroupID: p.GroupID, GroupSlug: "hq"}, group.FromContext(r.Context()))

			w.WriteHeader(204)
		})).ServeHTTP(w, r)

		assert.Equal(t, 204, w.Code)
	})

	t.Run("group lookup denies unknown identifiers without exposing existence", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest(http.MethodGet, "/api/v1/groups/unknown/signals", nil)
		r.SetPathValue("group", "unknown")
		r = r.WithContext(apitoken.WithPrincipal(r.Context(), apitoken.Principal{Username: "alice"}))
		w := httptest.NewRecorder()
		repo := permissionRepo{selected: group.Group{ID: "group-id", Slug: "hq", Role: group.Member}}
		RequireGroupAPI(repo, group.Viewer)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			assert.Fail(t, "unexpected group access")
		})).ServeHTTP(w, r)

		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("resolved viewer cannot write", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest(http.MethodPost, "/api/v1/groups/hq/signals", nil)
		r.SetPathValue("group", "hq")
		r = r.WithContext(apitoken.WithPrincipal(r.Context(), apitoken.Principal{Username: "alice"}))
		w := httptest.NewRecorder()
		repo := permissionRepo{selected: group.Group{ID: "group-id", Slug: "hq", Role: group.Viewer}}
		RequireGroupAPI(repo, group.Member)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			assert.Fail(t, "unexpected write access")
		})).ServeHTTP(w, r)

		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("malformed authorization is rejected by bearer adapter", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest("GET", "/api/v1/groups", nil)
		r.Header.Set("Authorization", "Bearer malformed")
		_, err := (auth.BearerAuthenticator{}).Authenticate(r)
		assert.ErrorIs(t, err, apitoken.ErrCredentials)
	})
}
