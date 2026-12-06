package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/containeroo/appkit/auth/session"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/internal/accounts"
)

func TestDurableSessions(t *testing.T) {
	t.Parallel()

	t.Run("survives session manager restart", func(t *testing.T) {
		t.Parallel()

		store := authStore(t)
		manager, _ := newSessions(store, time.Hour, "http://localhost", "")
		createInitialAdministratorErr := store.CreateInitialAdministrator(
			t.Context(),
			"oidc-operator",
			"hash",
		)
		require.NoError(t, createInitialAdministratorErr)

		linkTestIdentity(
			t,
			store,
			accounts.IdentityLink{
				Username: "oidc-operator",
				Issuer:   "issuer",
				Subject:  "sub",
			},
		)

		token, err := manager.Start(
			t.Context(),
			User{
				Name:    "oidc-operator",
				Issuer:  "issuer",
				Subject: "sub",
			},
		)
		require.NoError(t, err)

		restartedManager, _ := newSessions(store, time.Hour, "http://localhost", "")
		user, err := restartedManager.Resolve(t.Context(), token)
		require.NoError(t, err)
		assert.Equal(t, "oidc-operator", user.Name)
	})

	t.Run("returns not found for expired token hash", func(t *testing.T) {
		t.Parallel()

		store := authStore(t)
		adapter := sessionStore{repository: store}
		createErr := adapter.Create(
			t.Context(),
			"expired",
			User{Name: "admin", Local: true},
			time.Now().Add(-time.Second),
		)
		require.NoError(t, createErr)

		_, err := adapter.Lookup(t.Context(), "expired")

		require.ErrorIs(t, err, session.ErrNotFound)
	})

	t.Run("revokes hash", func(t *testing.T) {
		t.Parallel()

		store := authStore(t)
		adapter := sessionStore{repository: store}
		createErr := adapter.Create(
			t.Context(),
			"hash",
			User{Name: "admin", Local: true},
			time.Now().Add(time.Hour),
		)
		require.NoError(t, createErr)
		require.NoError(t, adapter.Revoke(t.Context(), "hash"))

		_, err := adapter.Lookup(t.Context(), "hash")

		require.ErrorIs(t, err, session.ErrNotFound)
	})

	t.Run("logout clears browser cookie", func(t *testing.T) {
		t.Parallel()

		service, err := New(t.Context(), localConfig(), authStore(t))
		require.NoError(t, err)

		recorder := httptest.NewRecorder()
		logoutErr := service.Logout(recorder, httptest.NewRequest(http.MethodPost, "/logout", nil))
		require.NoError(t, logoutErr)

		cookies := recorder.Result().Cookies()
		require.Len(t, cookies, 1)
		assert.Less(t, cookies[0].MaxAge, 0)
	})
}

func TestCookiePath(t *testing.T) {
	t.Parallel()

	t.Run("uses root for unprefixed deployment", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "/", cookiePath(""))
	})

	t.Run("scopes cookies to application prefix", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "/ui", cookiePath("/ui"))
	})
}
