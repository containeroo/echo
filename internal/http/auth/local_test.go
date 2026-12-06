package auth

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/internal/accounts"
)

func TestLocalAuthentication(t *testing.T) {
	t.Parallel()

	t.Run("setup signs in with a secure scoped cookie", func(t *testing.T) {
		t.Parallel()

		cfg := localConfig()
		cfg.RoutePrefix = "/ui"
		cfg.PublicURL = "https://echo.example/ui"
		service, err := New(t.Context(), cfg, authStore(t))
		require.NoError(t, err)

		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/ui/setup", nil)
		setupLocalErr := service.SetupLocal(
			recorder,
			request,
			testSetupToken,
			"admin",
			"correct-password",
		)
		require.NoError(t, setupLocalErr)

		cookies := recorder.Result().Cookies()
		require.Len(t, cookies, 1)

		cookie := cookies[0]

		assert.Equal(t, cookieName, cookie.Name)
		assert.Equal(t, "/ui", cookie.Path)
		assert.True(t, cookie.HttpOnly)
		assert.True(t, cookie.Secure)
		assert.Equal(t, http.SameSiteLaxMode, cookie.SameSite)

		authenticated := httptest.NewRequest(http.MethodGet, "/ui/", nil)
		authenticated.AddCookie(cookie)
		user, err := service.Authenticate(authenticated)
		require.NoError(t, err)
		assert.Equal(t, "admin", user.Name)
		assert.True(t, user.Local)
	})

	t.Run("incorrect bootstrap token cannot create an administrator", func(t *testing.T) {
		t.Parallel()

		service, err := New(t.Context(), localConfig(), authStore(t))
		require.NoError(t, err)

		err = service.SetupLocal(
			httptest.NewRecorder(),
			httptest.NewRequest(http.MethodPost, "/setup", nil),
			"wrong",
			"admin",
			"correct-password",
		)

		require.ErrorIs(t, err, appkitauth.ErrForbidden)
		assert.True(t, service.SetupRequired())
	})

	t.Run("setup cannot be repeated", func(t *testing.T) {
		t.Parallel()

		service, err := New(t.Context(), localConfig(), authStore(t))
		require.NoError(t, err)

		request := httptest.NewRequest(http.MethodPost, "/setup", nil)
		setupLocalErr := service.SetupLocal(
			httptest.NewRecorder(),
			request,
			testSetupToken,
			"admin",
			"correct-password",
		)
		require.NoError(t, setupLocalErr)

		err = service.SetupLocal(
			httptest.NewRecorder(),
			request,
			testSetupToken,
			"second",
			"other-password",
		)

		require.ErrorIs(t, err, accounts.ErrSetupComplete)
	})

	t.Run("wrong password is rejected without a cookie", func(t *testing.T) {
		t.Parallel()

		service, err := New(t.Context(), localConfig(), authStore(t))
		require.NoError(t, err)

		request := httptest.NewRequest(http.MethodPost, "/setup", nil)
		setupLocalErr := service.SetupLocal(
			httptest.NewRecorder(),
			request,
			testSetupToken,
			"admin",
			"correct-password",
		)
		require.NoError(t, setupLocalErr)

		recorder := httptest.NewRecorder()
		err = service.SignInLocal(recorder, request, "admin", "incorrect")

		require.ErrorIs(t, err, appkitauth.ErrInvalidCredentials)
		assert.Empty(t, recorder.Result().Cookies())
	})

	t.Run("password change revokes all existing local sessions", func(t *testing.T) {
		t.Parallel()

		service, err := New(t.Context(), localConfig(), authStore(t))
		require.NoError(t, err)

		request := httptest.NewRequest(http.MethodPost, "/setup", nil)
		recorder := httptest.NewRecorder()
		setupLocalErr := service.SetupLocal(
			recorder,
			request,
			testSetupToken,
			"admin",
			"correct-password",
		)
		require.NoError(t, setupLocalErr)

		oldCookie := recorder.Result().Cookies()[0]

		changeLocalPasswordErr := service.Accounts.ChangeLocalPassword(
			t.Context(),
			User{
				Name:  "admin",
				Local: true,
			},
			"correct-password",
			"new-password-2026",
		)
		require.NoError(t, changeLocalPasswordErr)

		oldRequest := httptest.NewRequest(http.MethodGet, "/", nil)
		oldRequest.AddCookie(oldCookie)
		_, err = service.Authenticate(oldRequest)

		require.ErrorIs(t, err, appkitauth.ErrUnauthenticated)

		signInLocalErr := service.SignInLocal(
			httptest.NewRecorder(),
			request,
			"admin",
			"correct-password",
		)
		require.ErrorIs(t, signInLocalErr, appkitauth.ErrInvalidCredentials)

		signInLocalErr2 := service.SignInLocal(
			httptest.NewRecorder(),
			request,
			"admin",
			"new-password-2026",
		)
		require.NoError(t, signInLocalErr2)
	})

	t.Run("rejects short password", func(t *testing.T) {
		t.Parallel()

		service, err := New(t.Context(), localConfig(), authStore(t))
		require.NoError(t, err)

		err = service.SetupLocal(
			httptest.NewRecorder(),
			httptest.NewRequest(http.MethodPost, "/setup", nil),
			testSetupToken,
			"admin",
			"short",
		)

		require.ErrorIs(t, err, accounts.ErrInvalidLocalInput)
	})

	t.Run("cannot begin OIDC in local mode", func(t *testing.T) {
		t.Parallel()

		service, err := New(t.Context(), localConfig(), authStore(t))
		require.NoError(t, err)

		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/login", nil)

		require.ErrorIs(t, service.BeginOIDC(recorder, request), appkitauth.ErrForbidden)

		completeOIDCErr := service.CompleteOIDC(recorder, request)
		require.ErrorIs(t, completeOIDCErr, appkitauth.ErrForbidden)
	})

	t.Run("rotated local cookie is revoked on logout", func(t *testing.T) {
		t.Parallel()

		service, err := New(t.Context(), localConfig(), authStore(t))
		require.NoError(t, err)

		setup := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/setup", nil)
		setupLocalErr := service.SetupLocal(
			setup,
			request,
			testSetupToken,
			"admin",
			"correct-password",
		)
		require.NoError(t, setupLocalErr)

		authenticated := httptest.NewRequest(http.MethodGet, "/", nil)
		authenticated.AddCookie(setup.Result().Cookies()[0])
		require.NoError(t, service.Logout(httptest.NewRecorder(), authenticated))

		_, err = service.Authenticate(authenticated)

		require.ErrorIs(t, err, appkitauth.ErrUnauthenticated)
	})
}

func TestSetupLocalDiagnostics(t *testing.T) {
	t.Parallel()

	t.Run("SetupLocalDiagnostics", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer
		cfg := localConfig()
		cfg.Logger = slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		service, err := New(t.Context(), cfg, authStore(t))
		require.NoError(t, err)

		request := httptest.NewRequest(http.MethodPost, "/setup", nil)
		err = service.SetupLocal(
			httptest.NewRecorder(),
			request,
			"wrong-private-token",
			"private-user",
			"private-password",
		)
		require.ErrorIs(t, err, appkitauth.ErrForbidden)
		assert.Contains(t, logs.String(), `"reason":"invalid_setup_authorization"`)
		assert.True(t, service.SetupRequired())

		setupLocalErr := service.SetupLocal(
			httptest.NewRecorder(),
			request,
			testSetupToken,
			"private-user",
			"private-password",
		)
		require.NoError(t, setupLocalErr)
		assert.Contains(t, logs.String(), `"event":"initial_setup_completed"`)
		assert.False(t, service.SetupRequired())
		assert.NotContains(t, logs.String(), testSetupToken)
		assert.NotContains(t, logs.String(), "wrong-private-token")
		assert.NotContains(t, logs.String(), "private-user")
		assert.NotContains(t, logs.String(), "private-password")

	})
}

func TestSignInLocalDiagnostics(t *testing.T) {
	t.Parallel()

	t.Run("SignInLocalDiagnostics", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer
		cfg := localConfig()
		cfg.Logger = slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		service, err := New(t.Context(), cfg, authStore(t))
		require.NoError(t, err)

		request := httptest.NewRequest(http.MethodPost, "/login", nil)
		err = service.SignInLocal(
			httptest.NewRecorder(),
			request,
			"private-user",
			"private-password",
		)

		require.ErrorIs(t, err, appkitauth.ErrInvalidCredentials)
		assert.Contains(t, logs.String(), `"reason":"credentials_rejected"`)
		assert.NotContains(t, logs.String(), "private-user")
		assert.NotContains(t, logs.String(), "private-password")

	})
}
