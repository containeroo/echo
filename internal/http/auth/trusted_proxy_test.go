package auth

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/appkit/auth/proxy"
	"github.com/containeroo/echo/internal/accounts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// proxyService configures the same trusted ingress settings used by the HTTP adapter.
func proxyService(t *testing.T, logger *slog.Logger) *Service {
	t.Helper()

	mode := appkitauth.ModeProxy
	store := authStore(t)
	createInitialAdministratorErr := store.CreateInitialAdministrator(t.Context(), "local-admin", "hash")
	require.NoError(t, createInitialAdministratorErr)

	linkTestIdentity(
		t,
		store,
		accounts.IdentityLink{
			Username: "local-admin",
			Issuer:   proxyIssuer,
			Subject:  "operator",
		},
	)

	service, err := New(
		t.Context(),
		Config{
			Logger:        logger,
			Mode:          mode,
			Proxy:         testProxyConfig(),
			AllowedGroups: []string{"echo-admins", "platform-admins"},
		},
		store,
	)
	require.NoError(t, err)

	return service
}

func TestTrustedProxy(t *testing.T) {
	t.Parallel()

	t.Run("accepts an administrator asserted by a trusted ingress", func(t *testing.T) {
		t.Parallel()

		service := proxyService(t, testLogger())
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.RemoteAddr = "127.0.0.1:12345"
		request.Header.Set("X-Forwarded-User", "operator")
		request.Header.Set("X-Forwarded-Groups", "operators")
		request.Header.Add("X-Forwarded-Groups", "platform-admins")

		user, err := service.Authenticate(request)
		require.NoError(t, err)
		assert.Equal(t, "local-admin", user.Name)

		request.Header.Set("X-Forwarded-User", "local-admin")
		_, err = service.Authenticate(request)

		require.ErrorIs(t, err, appkitauth.ErrForbidden)
	})

	t.Run("rejects an untrusted immediate peer", func(t *testing.T) {
		t.Parallel()

		service := proxyService(t, testLogger())
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.RemoteAddr = "198.51.100.10:12345"
		request.Header.Set("X-Forwarded-User", "operator")
		request.Header.Set("X-Forwarded-Groups", "echo-admins")

		_, err := service.Authenticate(request)

		require.ErrorIs(t, err, appkitauth.ErrUnauthenticated)
	})

	t.Run("requires exact administrator group membership", func(t *testing.T) {
		t.Parallel()

		service := proxyService(t, testLogger())
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.RemoteAddr = "127.0.0.1:12345"
		request.Header.Set("X-Forwarded-User", "operator")
		request.Header.Set("X-Forwarded-Groups", "echo-admins-extra")

		_, err := service.Authenticate(request)

		require.ErrorIs(t, err, appkitauth.ErrForbidden)
	})

	t.Run("refuses local sign-in and logout in proxy mode", func(t *testing.T) {
		t.Parallel()

		service := proxyService(t, testLogger())
		request := httptest.NewRequest(http.MethodPost, "/login", nil)
		recorder := httptest.NewRecorder()

		signInLocalErr := service.SignInLocal(recorder, request, "admin", "password")
		require.ErrorIs(t, signInLocalErr, appkitauth.ErrForbidden)
		require.ErrorContains(t, service.Logout(recorder, request), "identity provider")
	})

	t.Run("rejects proxy configurations without trusted peers", func(t *testing.T) {
		t.Parallel()

		mode := appkitauth.ModeProxy
		cfg := testProxyConfig()
		cfg.TrustedCIDRs = nil
		_, err := New(
			t.Context(),
			Config{
				Logger:        testLogger(),
				Mode:          mode,
				Proxy:         cfg,
				AllowedGroups: []string{"echo-admins"},
			},
			authStore(t),
		)

		require.Error(t, err)
	})
}

func TestExternalSetup(t *testing.T) {
	t.Parallel()

	t.Run("ExternalSetup", func(t *testing.T) {
		t.Parallel()

		store := authStore(t)
		mode := appkitauth.ModeProxy
		cfg := Config{
			Logger:          testLogger(),
			Mode:            mode,
			Proxy:           testProxyConfig(),
			AllowedGroups:   []string{"admins"},
			SetupToken:      testSetupToken,
			LocalLogin:      true,
			SessionLifetime: time.Hour,
		}
		service, err := New(t.Context(), cfg, store)
		require.NoError(t, err)

		request := httptest.NewRequest(http.MethodPost, "/setup", nil)
		response := httptest.NewRecorder()
		setupLocalErr := service.SetupLocal(
			response,
			request,
			testSetupToken,
			"owner",
			"correct-password",
		)
		require.NoError(t, setupLocalErr)
		setupCookies := response.Result().Cookies()
		require.Len(t, setupCookies, 1)
		setupRequest := httptest.NewRequest(http.MethodGet, "/", nil)
		setupRequest.AddCookie(setupCookies[0])
		owner, err := service.Authenticate(setupRequest)
		require.NoError(t, err)
		assert.Equal(t, "owner", owner.Name)
		assert.True(t, owner.Local)

		request.RemoteAddr = "127.0.0.1:1234"
		request.Header.Set("X-Forwarded-User", "external-owner")
		request.Header.Set("X-Forwarded-Groups", "admins")
		_, err = service.Authenticate(request)
		require.ErrorIs(t, err, appkitauth.ErrForbidden)

		login := httptest.NewRecorder()
		signInLocalErr := service.SignInLocal(
			login,
			httptest.NewRequest(http.MethodPost, "/auth/local", nil),
			"owner",
			"correct-password",
		)
		require.NoError(t, signInLocalErr)

		recoveryRequest := httptest.NewRequest(http.MethodGet, "/", nil)

		require.Len(t, login.Result().Cookies(), 1)

		recoveryRequest.AddCookie(login.Result().Cookies()[0])
		owner, err = service.Authenticate(recoveryRequest)
		require.NoError(t, err)
		assert.True(t, owner.Local)

		updateIdentityErr := service.Accounts.UpdateIdentity(
			t.Context(),
			owner,
			"owner",
			"external-owner",
			true,
		)
		require.NoError(t, updateIdentityErr)

		// Existing mappings remain usable after recovery is disabled.
		cfg.LocalLogin = false
		cfg.SetupToken = ""
		service, err = New(t.Context(), cfg, store)
		require.NoError(t, err)

		_, err = service.Authenticate(setupRequest)
		require.ErrorIs(t, err, appkitauth.ErrUnauthenticated)

		actor, err := service.Authenticate(request)
		require.NoError(t, err)
		assert.Equal(t, "owner", actor.Name)

		createLocalUserErr := service.Accounts.CreateLocalUser(
			t.Context(),
			actor,
			"second",
			"correct-password",
		)
		require.ErrorIs(t, createLocalUserErr, appkitauth.ErrForbidden)

		updateIdentityErr2 := service.Accounts.UpdateIdentity(
			t.Context(),
			actor,
			"second",
			"external-second",
			true,
		)
		require.ErrorIs(t, updateIdentityErr2, accounts.ErrAccountUnavailable)

		request.Header.Set("X-Forwarded-User", "external-second")
		_, err = service.Authenticate(request)

		require.ErrorIs(t, err, appkitauth.ErrForbidden)

		pending, err := service.Accounts.PendingIdentities(t.Context())
		require.NoError(t, err)
		assert.Equal(t, []string{"external-second"}, pending)

		approveExternalAccountErr := service.Accounts.ApproveExternalAccount(
			t.Context(),
			actor,
			"second",
			"external-second",
		)
		require.NoError(t, approveExternalAccountErr)

		pending, err = service.Accounts.PendingIdentities(t.Context())
		require.NoError(t, err)
		assert.Empty(t, pending)

		second, err := service.Authenticate(request)
		require.NoError(t, err)
		assert.Equal(t, "second", second.Name)

		setLocalAccessErr := service.Accounts.SetLocalAccess(
			t.Context(),
			actor,
			"second",
			false,
		)
		require.NoError(t, setLocalAccessErr)

		_, err = service.Authenticate(request)

		require.ErrorIs(t, err, appkitauth.ErrForbidden)

	})
}

func TestTrustedProxyWithoutGroupRequirement(t *testing.T) {
	t.Parallel()

	t.Run("requires an approved identity even when groups are optional", func(t *testing.T) {
		t.Parallel()

		store := authStore(t)
		createInitialAdministratorErr := store.CreateInitialAdministrator(t.Context(), "local-admin", "hash")
		require.NoError(t, createInitialAdministratorErr)

		linkTestIdentity(
			t,
			store,
			accounts.IdentityLink{
				Username: "local-admin",
				Issuer:   proxyIssuer,
				Subject:  "operator",
			},
		)
		cfg := testProxyConfig()
		cfg.GroupHeaders = nil
		service, err := New(
			t.Context(),
			Config{
				Logger: testLogger(),
				Mode:   appkitauth.ModeProxy,
				Proxy:  cfg,
			},
			store,
		)
		require.NoError(t, err)

		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.RemoteAddr = "127.0.0.1:12345"
		request.Header.Set("X-Forwarded-User", "operator")

		user, err := service.Authenticate(request)
		require.NoError(t, err)
		assert.Equal(t, "local-admin", user.Name)

		request.Header.Set("X-Forwarded-User", "unapproved")
		_, err = service.Authenticate(request)
		require.ErrorIs(t, err, appkitauth.ErrForbidden)

		request.Header.Set("X-Forwarded-User", "operator")
		request.RemoteAddr = "198.51.100.10:12345"
		_, err = service.Authenticate(request)
		require.ErrorIs(t, err, appkitauth.ErrUnauthenticated)
	})
}

// testProxyConfig supplies resolved framework headers and an explicit loopback trust boundary.
func testProxyConfig() proxy.Config {
	cfg := proxy.Defaults()
	cfg.TrustedCIDRs = []string{"127.0.0.1/32"}

	return cfg
}

// TestAuthenticateProxyDiagnostics verifies that logs explain denial without exposing identity values.
func TestAuthenticateProxyDiagnostics(t *testing.T) {
	t.Parallel()

	t.Run("untrusted peer", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		service := proxyService(t, logger)
		trust := service.proxy.Trust
		calls := 0
		service.proxy.Trust = func(r *http.Request) bool {
			calls++
			return trust(r)
		}
		request := httptest.NewRequest(http.MethodGet, "/?secret=private-query", nil)
		request.RemoteAddr = "198.51.100.10:12345"
		request.Header.Set("Authorization", "Bearer private-token")
		request.Header.Set("Cookie", "private-cookie=secret")
		request.Header.Set("X-Forwarded-User", "private-subject")
		request.Header.Set("X-Forwarded-Groups", "private-group")

		_, err := service.Authenticate(request)

		require.ErrorIs(t, err, appkitauth.ErrUnauthenticated)
		require.ErrorIs(t, err, proxy.ErrUntrustedProxy)
		assert.Equal(t, 1, calls)
		assert.Contains(t, logs.String(), `"level":"DEBUG"`)
		assert.Contains(t, logs.String(), `"auth_mode":"proxy"`)
		assert.Contains(t, logs.String(), `"event":"proxy_authentication_rejected"`)
		assert.Contains(t, logs.String(), `"reason":"untrusted_proxy"`)
		assert.NotContains(t, logs.String(), "private-subject")
		assert.NotContains(t, logs.String(), "private-group")
		assert.NotContains(t, logs.String(), "private-token")
		assert.NotContains(t, logs.String(), "private-cookie")
		assert.NotContains(t, logs.String(), "private-query")
	})

	t.Run("missing identity headers", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		service := proxyService(t, logger)
		request := httptest.NewRequest(http.MethodGet, "/?secret=private-query", nil)
		request.RemoteAddr = "127.0.0.1:12345"
		request.Header.Set("Authorization", "Bearer private-token")
		request.Header.Set("Cookie", "private-cookie=secret")
		request.Header.Set("X-Forwarded-Groups", "private-group")

		_, err := service.Authenticate(request)

		require.ErrorIs(t, err, appkitauth.ErrUnauthenticated)
		require.ErrorIs(t, err, proxy.ErrMissingIdentity)
		assert.Contains(t, logs.String(), `"level":"DEBUG"`)
		assert.Contains(t, logs.String(), `"auth_mode":"proxy"`)
		assert.Contains(t, logs.String(), `"event":"proxy_authentication_rejected"`)
		assert.Contains(t, logs.String(), `"reason":"missing_identity_headers"`)
		assert.NotContains(t, logs.String(), "private-subject")
		assert.NotContains(t, logs.String(), "private-group")
		assert.NotContains(t, logs.String(), "private-token")
		assert.NotContains(t, logs.String(), "private-cookie")
		assert.NotContains(t, logs.String(), "private-query")
	})

	t.Run("missing groups", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		service := proxyService(t, logger)
		request := httptest.NewRequest(http.MethodGet, "/?secret=private-query", nil)
		request.RemoteAddr = "127.0.0.1:12345"
		request.Header.Set("Authorization", "Bearer private-token")
		request.Header.Set("Cookie", "private-cookie=secret")
		request.Header.Set("X-Forwarded-User", "private-subject")

		_, err := service.Authenticate(request)

		require.ErrorIs(t, err, appkitauth.ErrForbidden)
		assert.Contains(t, logs.String(), `"level":"DEBUG"`)
		assert.Contains(t, logs.String(), `"auth_mode":"proxy"`)
		assert.Contains(t, logs.String(), `"event":"external_authorization_rejected"`)
		assert.Contains(t, logs.String(), `"reason":"missing_groups"`)
		assert.NotContains(t, logs.String(), "private-subject")
		assert.NotContains(t, logs.String(), "private-group")
		assert.NotContains(t, logs.String(), "private-token")
		assert.NotContains(t, logs.String(), "private-cookie")
		assert.NotContains(t, logs.String(), "private-query")
		assert.Contains(t, logs.String(), `"required_groups":["echo-admins","platform-admins"]`)
		assert.Contains(t, logs.String(), `"received_group_count":0`)

		pending, err := service.Accounts.PendingIdentities(t.Context())
		require.NoError(t, err)
		assert.Empty(t, pending)
	})

	t.Run("nonmatching groups", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		service := proxyService(t, logger)
		request := httptest.NewRequest(http.MethodGet, "/?secret=private-query", nil)
		request.RemoteAddr = "127.0.0.1:12345"
		request.Header.Set("Authorization", "Bearer private-token")
		request.Header.Set("Cookie", "private-cookie=secret")
		request.Header.Set("X-Forwarded-User", "private-subject")
		request.Header.Set("X-Forwarded-Groups", "private-group")

		_, err := service.Authenticate(request)

		require.ErrorIs(t, err, appkitauth.ErrForbidden)
		assert.Contains(t, logs.String(), `"level":"DEBUG"`)
		assert.Contains(t, logs.String(), `"auth_mode":"proxy"`)
		assert.Contains(t, logs.String(), `"event":"external_authorization_rejected"`)
		assert.Contains(t, logs.String(), `"reason":"group_mismatch"`)
		assert.NotContains(t, logs.String(), "private-subject")
		assert.NotContains(t, logs.String(), "private-group")
		assert.NotContains(t, logs.String(), "private-token")
		assert.NotContains(t, logs.String(), "private-cookie")
		assert.NotContains(t, logs.String(), "private-query")
		assert.Contains(t, logs.String(), `"required_groups":["echo-admins","platform-admins"]`)
		assert.Contains(t, logs.String(), `"received_group_count":1`)

		pending, err := service.Accounts.PendingIdentities(t.Context())
		require.NoError(t, err)
		assert.Empty(t, pending)
	})

	t.Run("missing administrator mapping", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		service := proxyService(t, logger)
		request := httptest.NewRequest(http.MethodGet, "/?secret=private-query", nil)
		request.RemoteAddr = "127.0.0.1:12345"
		request.Header.Set("Authorization", "Bearer private-token")
		request.Header.Set("Cookie", "private-cookie=secret")
		request.Header.Set("X-Forwarded-User", "private-subject")
		request.Header.Set("X-Forwarded-Groups", "echo-admins")

		_, err := service.Authenticate(request)

		require.ErrorIs(t, err, appkitauth.ErrForbidden)
		require.ErrorIs(t, err, ErrExternalAccountUnavailable)
		assert.Contains(t, logs.String(), `"level":"DEBUG"`)
		assert.Contains(t, logs.String(), `"auth_mode":"proxy"`)
		assert.Contains(t, logs.String(), `"event":"external_authorization_rejected"`)
		assert.Contains(t, logs.String(), `"reason":"no_enabled_account_mapping"`)
		assert.NotContains(t, logs.String(), "private-subject")
		assert.NotContains(t, logs.String(), "private-group")
		assert.NotContains(t, logs.String(), "private-token")
		assert.NotContains(t, logs.String(), "private-cookie")
		assert.NotContains(t, logs.String(), "private-query")
	})

	t.Run("debug disabled suppresses expected rejection", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logs, nil))
		service := proxyService(t, logger)
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.RemoteAddr = "127.0.0.1:12345"
		request.Header.Set("X-Forwarded-User", "operator")
		request.Header.Set("X-Forwarded-Groups", "other")

		_, err := service.Authenticate(request)

		require.ErrorIs(t, err, appkitauth.ErrForbidden)
		assert.Empty(t, logs.String())
	})

	t.Run("successful authentication does not log a rejection", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		service := proxyService(t, logger)
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.RemoteAddr = "127.0.0.1:12345"
		request.Header.Set("X-Forwarded-User", "operator")
		request.Header.Set("X-Forwarded-Groups", "echo-admins")

		user, err := service.Authenticate(request)

		require.NoError(t, err)
		assert.Equal(t, "local-admin", user.Name)
		assert.Empty(t, logs.String())
	})
}

func TestProxyStableSubjectAndProfile(t *testing.T) {
	t.Parallel()
	service := proxyService(t, testLogger())
	service.proxy.SubjectHeaders = []string{"X-Auth-Request-Subject"}
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.RemoteAddr = "127.0.0.1:12345"
	request.Header.Set("X-Auth-Request-User", "changed-username")
	request.Header.Set("X-Forwarded-Groups", "platform-admins")
	request.Header.Set("X-Auth-Request-Email", "operator@example.test")
	request.Header.Set("X-Auth-Request-Name", "Original Name")
	_, err := service.Authenticate(request)
	require.ErrorIs(t, err, proxy.ErrMissingSubject)
	request.Header.Set("X-Auth-Request-Subject", "operator")
	user, err := service.Authenticate(request)
	require.NoError(t, err)
	assert.Equal(t, "local-admin", user.Name)
	assert.Equal(t, "operator@example.test", user.Profile.Email)
	assert.Equal(t, "Original Name", user.Profile.Label(user.Name))
	require.NoError(t, service.Accounts.UpdateDisplayName(t.Context(), user, "  My Name  "))
	request.Header.Set("X-Auth-Request-Name", "New Provider Name")
	user, err = service.Authenticate(request)
	require.NoError(t, err)
	assert.Equal(t, "New Provider Name", user.Profile.DisplayName)
	assert.Equal(t, "My Name", user.Profile.Label(user.Name))
	require.ErrorIs(t, service.Accounts.UpdateDisplayName(t.Context(), user, "bad\x00name"), accounts.ErrInvalidLocalInput)
	require.NoError(t, service.Accounts.UpdateDisplayName(t.Context(), user, ""))
	user, err = service.Authenticate(request)
	require.NoError(t, err)
	assert.Equal(t, "New Provider Name", user.Profile.Label(user.Name))
}
