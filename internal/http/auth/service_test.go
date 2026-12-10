package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/appkit/auth/session"
	"github.com/containeroo/echo/internal/accounts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSetupState verifies that request-time state is cached while initial writes stay atomic.
func TestSetupState(t *testing.T) {
	t.Parallel()

	t.Run("fresh installation starts with setup enabled", func(t *testing.T) {
		t.Parallel()

		service, err := New(t.Context(), localConfig(), authStore(t))
		require.NoError(t, err)
		assert.True(t, service.SetupRequired())
	})

	t.Run("setup state remains available without a database query", func(t *testing.T) {
		t.Parallel()

		store := authStore(t)
		service, err := New(t.Context(), localConfig(), store)
		require.NoError(t, err)

		store.Close()

		assert.True(t, service.SetupRequired())
	})

	t.Run("successful database commit immediately disables setup", func(t *testing.T) {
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
		assert.False(t, service.SetupRequired())

		setupLocalErr2 := service.SetupLocal(
			httptest.NewRecorder(),
			request,
			testSetupToken,
			"other",
			"other-password",
		)
		require.ErrorIs(t, setupLocalErr2, accounts.ErrSetupComplete)
	})

	t.Run("stale service synchronizes after another service completes setup", func(t *testing.T) {
		t.Parallel()

		store := authStore(t)
		first, err := New(t.Context(), localConfig(), store)
		require.NoError(t, err)

		second, err := New(t.Context(), localConfig(), store)
		require.NoError(t, err)
		require.True(t, second.SetupRequired())

		request := httptest.NewRequest(http.MethodPost, "/setup", nil)
		setupLocalErr := first.SetupLocal(
			httptest.NewRecorder(),
			request,
			testSetupToken,
			"admin",
			"correct-password",
		)
		require.NoError(t, setupLocalErr)
		assert.False(t, first.SetupRequired())
		assert.True(t, second.SetupRequired(), "other instances cache their own startup state")

		setupLocalErr2 := second.SetupLocal(
			httptest.NewRecorder(),
			request,
			testSetupToken,
			"other",
			"other-password",
		)
		require.ErrorIs(t, setupLocalErr2, accounts.ErrSetupComplete)
		assert.False(t, second.SetupRequired())
	})

	t.Run("simultaneous submissions create exactly one administrator", func(t *testing.T) {
		t.Parallel()

		store := authStore(t)
		service, err := New(t.Context(), localConfig(), store)
		require.NoError(t, err)

		start := make(chan struct{})
		results := make(chan error, 2)
		for _, name := range []string{"first", "second"} {
			go func() {
				<-start
				request := httptest.NewRequest(http.MethodPost, "/setup", nil).WithContext(t.Context())
				results <- service.SetupLocal(
					httptest.NewRecorder(),
					request,
					testSetupToken,
					name,
					"correct-password",
				)
			}()
		}

		close(start)

		successes, conflicts := 0, 0
		for range 2 {
			err := <-results
			switch {
			case err == nil:
				successes++
			case errors.Is(err, accounts.ErrSetupComplete):
				conflicts++
			default:
				assert.NoError(t, err)
			}
		}

		assert.Equal(t, 1, successes)
		assert.Equal(t, 1, conflicts)
		assert.False(t, service.SetupRequired())

		users, err := store.LocalUsers(t.Context())
		require.NoError(t, err)
		require.Len(t, users, 1)
	})

	t.Run("session failure after commit leaves setup disabled and login available", func(t *testing.T) {
		t.Parallel()

		store := authStore(t)
		service, err := New(t.Context(), localConfig(), store)
		require.NoError(t, err)

		failure := errors.New("session persistence unavailable")
		service.sessions.Store = failingSessionStore{Store: service.sessions.Store, err: failure}

		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/setup", nil).WithContext(t.Context())
		err = service.SetupLocal(
			response,
			request,
			testSetupToken,
			"admin",
			"correct-password",
		)

		require.ErrorIs(t, err, failure)
		assert.Empty(t, response.Result().Cookies())
		assert.False(t, service.SetupRequired())

		required, err := store.SetupRequired(t.Context())
		require.NoError(t, err)
		assert.False(t, required)

		setupLocalErr := service.SetupLocal(
			httptest.NewRecorder(),
			request,
			testSetupToken,
			"other",
			"correct-password",
		)
		require.ErrorIs(t, setupLocalErr, accounts.ErrSetupComplete)

		// The regular login manager still uses the healthy session store.
		login := httptest.NewRecorder()
		signInLocalErr := service.SignInLocal(login, request, "admin", "correct-password")
		require.NoError(t, signInLocalErr)
		require.Len(t, login.Result().Cookies(), 1)

		authenticated := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(t.Context())
		authenticated.AddCookie(login.Result().Cookies()[0])
		user, err := service.Authenticate(authenticated)
		require.NoError(t, err)
		assert.Equal(t, "admin", user.Name)
	})

	t.Run("initialized installation starts disabled without a setup token", func(t *testing.T) {
		t.Parallel()

		store := authStore(t)
		createInitialAdministratorErr := store.CreateInitialAdministrator(t.Context(), "admin", "hash")
		require.NoError(t, createInitialAdministratorErr)

		cfg := localConfig()
		cfg.SetupToken = ""

		service, err := New(t.Context(), cfg, store)
		require.NoError(t, err)
		assert.False(t, service.SetupRequired())
	})
}

// failingSessionStore injects a session-write failure while preserving reads and revocation.
type failingSessionStore struct {
	// Store delegates session lookup and revocation to the real persistence adapter.
	session.Store[User]
	// err is the failure returned when setup tries to persist its first session.
	err error
}

// Create simulates unavailable session persistence after the administrator has committed.
func (s failingSessionStore) Create(
	context.Context,
	string,
	User,
	time.Time,
) error {
	return s.err
}

func TestProxyRecoveryLogin(t *testing.T) {
	t.Parallel()

	t.Run("ProxyRecoveryLogin", func(t *testing.T) {
		t.Parallel()

		cfg := localConfig()
		cfg.Mode = appkitauth.ModeProxy
		cfg.Proxy = testProxyConfig()
		cfg.AllowedGroups = []string{"admins"}
		cfg.LocalLogin = true
		cfg.AllowUserRegistration = true
		service, err := New(t.Context(), cfg, authStore(t))
		require.NoError(t, err)

		request := httptest.NewRequest(http.MethodPost, "/setup", nil)
		setupLocalErr := service.SetupLocal(
			httptest.NewRecorder(),
			request,
			testSetupToken,
			"founder",
			"correct-password",
		)
		require.NoError(t, setupLocalErr)

		response := httptest.NewRecorder()
		signInLocalErr := service.SignInLocal(
			response,
			request,
			"founder",
			"correct-password",
		)
		require.NoError(t, signInLocalErr)

		cookies := response.Result().Cookies()
		require.Len(t, cookies, 1)

		// A recovery session does not depend on the external proxy's identity headers.
		authenticated := httptest.NewRequest(http.MethodGet, "/", nil)
		authenticated.AddCookie(cookies[0])
		user, err := service.Authenticate(authenticated)
		require.NoError(t, err)
		assert.True(t, user.Local)
		assert.Equal(t, "founder", user.Name)

		createLocalUserErr := service.Accounts.CreateLocalUser(
			t.Context(),
			user,
			"recovery-admin",
			"correct-password",
		)
		require.NoError(t, createLocalUserErr)

		service.recovery = false
		_, err = service.Authenticate(authenticated)
		require.ErrorIs(t, err, appkitauth.ErrUnauthenticated)

	})
}

func TestRecoveryDuringOIDCOutage(t *testing.T) {
	t.Parallel()

	t.Run("RecoveryDuringOIDCOutage", func(t *testing.T) {
		t.Parallel()

		cfg := localConfig()
		store := authStore(t)
		localService, err := New(t.Context(), cfg, store)
		require.NoError(t, err)

		request := httptest.NewRequest(http.MethodPost, "/auth/local", nil)
		setupLocalErr := localService.SetupLocal(
			httptest.NewRecorder(),
			request,
			testSetupToken,
			"owner",
			"correct-password",
		)
		require.NoError(t, setupLocalErr)

		mode := appkitauth.ModeOIDC
		cfg.Mode = mode
		cfg.LocalLogin = true
		cfg.OIDC.Issuer = "http://127.0.0.1:1"
		cfg.OIDC.GroupClaim = "groups"
		cfg.AllowedGroups = []string{"echo-admins"}
		service, err := New(t.Context(), cfg, store)
		require.NoError(t, err)

		response := httptest.NewRecorder()
		signInLocalErr := service.SignInLocal(
			response,
			request,
			"owner",
			"correct-password",
		)
		require.NoError(t, signInLocalErr)

		request.AddCookie(response.Result().Cookies()[0])
		user, err := service.Authenticate(request)
		require.NoError(t, err)
		assert.True(t, user.Local)

		_, err = service.resolveExternal(
			t.Context(),
			appkitauth.ExternalIdentity{
				Issuer:   cfg.OIDC.Issuer,
				Subject:  "provider-subject",
				Username: "provider-user",
			},
		)

		require.ErrorIs(t, err, appkitauth.ErrForbidden)

		updateIdentityErr := service.Accounts.UpdateIdentity(
			t.Context(),
			user,
			"owner",
			"provider-subject",
			true,
		)
		require.NoError(t, updateIdentityErr)

		links, err := service.Accounts.IdentityLinks(t.Context())
		require.NoError(t, err)
		require.Len(t, links, 1)
		assert.Equal(t, cfg.OIDC.Issuer, links[0].Issuer)

		service.recovery = false
		_, err = service.Authenticate(request)

		require.ErrorIs(t, err, appkitauth.ErrUnauthenticated)

	})
}

func TestOIDCSetupSession(t *testing.T) {
	t.Parallel()

	t.Run("setup signs in without provider discovery", func(t *testing.T) {
		t.Parallel()

		store := authStore(t)
		cfg := localConfig()
		cfg.Mode = appkitauth.ModeOIDC
		cfg.LocalLogin = true
		cfg.OIDC.Issuer = "http://127.0.0.1:1"
		cfg.PublicURL = "https://echo.example/ui"
		cfg.RoutePrefix = "/ui"
		service, err := New(t.Context(), cfg, store)
		require.NoError(t, err)

		setup := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/ui/setup", nil)
		require.NoError(t, service.SetupLocal(setup, request, testSetupToken, "admin", "correct-password"))
		assert.False(t, service.SetupRequired())
		assert.Nil(t, service.oidc)

		cookies := setup.Result().Cookies()
		require.Len(t, cookies, 1)
		cookie := cookies[0]
		assert.Equal(t, cookieName, cookie.Name)
		assert.Equal(t, "/ui", cookie.Path)
		assert.True(t, cookie.HttpOnly)
		assert.True(t, cookie.Secure)
		assert.Equal(t, http.SameSiteLaxMode, cookie.SameSite)

		// Another replica can accept the setup session without contacting the provider.
		service, err = New(t.Context(), cfg, store)
		require.NoError(t, err)
		request = httptest.NewRequest(http.MethodGet, "/ui/", nil)
		request.AddCookie(cookie)
		user, err := service.Authenticate(request)
		require.NoError(t, err)
		assert.Equal(t, "admin", user.Name)
		assert.True(t, user.Local)
		assert.Nil(t, service.oidc)

		require.NoError(t, service.Logout(httptest.NewRecorder(), request))
		_, err = service.Authenticate(request)
		require.ErrorIs(t, err, appkitauth.ErrUnauthenticated)
	})
}

func TestRefreshSetup(t *testing.T) {
	t.Parallel()

	t.Run("observes completed setup and stops querying", func(t *testing.T) {
		t.Parallel()

		repo := &setupRepoFixture{required: true}
		s, err := New(t.Context(), localConfig(), repo)
		require.NoError(t, err)
		repo.required = false
		require.NoError(t, s.RefreshSetup(t.Context()))
		assert.False(t, s.SetupRequired())
		repo.err = errors.New("unexpected query")
		require.NoError(t, s.RefreshSetup(t.Context()))
		assert.Equal(t, 2, repo.calls)
	})

	t.Run("failed refresh keeps bootstrap state", func(t *testing.T) {
		t.Parallel()

		repo := &setupRepoFixture{required: true}
		s, err := New(t.Context(), localConfig(), repo)
		require.NoError(t, err)
		repo.err = errors.New("database unavailable")
		repo.required = false
		require.ErrorIs(t, s.RefreshSetup(t.Context()), repo.err)
		assert.True(t, s.SetupRequired())
	})
}
