package auth

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	appkitauth "github.com/containeroo/appkit/auth"
	appkitconfig "github.com/containeroo/appkit/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/internal/accounts"
)

func TestExternalAuthorization(t *testing.T) {
	t.Parallel()

	t.Run("accepts either administrator group in proxy mode", func(t *testing.T) {
		t.Parallel()

		groups := []string{"echo-admins", "platform-admins"}
		policy, err := newExternalAuthorization(Config{
			Mode:          appkitauth.ModeProxy,
			Proxy:         testProxyConfig(),
			AllowedGroups: groups,
		})
		require.NoError(t, err)

		groups[0] = "changed"

		allowed := policy.permits(appkitauth.ExternalIdentity{Groups: []string{"echo-admins"}})
		assert.True(t, allowed)

		allowed2 := policy.permits(appkitauth.ExternalIdentity{Groups: []string{"platform-admins"}})
		assert.True(t, allowed2)

		allowed3 := policy.permits(appkitauth.ExternalIdentity{
			Groups: []string{"changed", "echo-admins-extra"},
		})
		assert.False(t, allowed3)
		assert.False(t, policy.permits(appkitauth.ExternalIdentity{}))
	})

	t.Run("applies the same policy in OIDC mode", func(t *testing.T) {
		t.Parallel()

		policy, err := newExternalAuthorization(Config{
			Mode:          appkitauth.ModeOIDC,
			OIDC:          appkitconfig.OIDC{GroupClaim: "groups"},
			AllowedGroups: []string{"echo-admins", "platform-admins"},
		})
		require.NoError(t, err)

		allowed := policy.permits(appkitauth.ExternalIdentity{Groups: []string{"platform-admins"}})
		assert.True(t, allowed)
		assert.False(t, policy.permits(appkitauth.ExternalIdentity{}))
	})

	t.Run("OIDC permits verified identities without a configured group claim", func(t *testing.T) {
		t.Parallel()

		policy, err := newExternalAuthorization(Config{Mode: appkitauth.ModeOIDC})

		require.NoError(t, err)
		assert.True(t, policy.permits(appkitauth.ExternalIdentity{}))

		allowed := policy.permits(appkitauth.ExternalIdentity{Groups: []string{"readers"}})
		assert.True(t, allowed)
	})

	t.Run("rejects blank configured groups", func(t *testing.T) {
		t.Parallel()

		_, err := newExternalAuthorization(Config{
			Mode:          appkitauth.ModeProxy,
			AllowedGroups: []string{"admins", " "},
		})

		require.ErrorContains(t, err, "blank groups")
	})

	t.Run("rejects missing group headers with restricted proxy access", func(t *testing.T) {
		t.Parallel()

		_, err := newExternalAuthorization(Config{
			Mode:          appkitauth.ModeProxy,
			AllowedGroups: []string{"admins"},
		})

		require.ErrorContains(t, err, "trusted-group-headers")
	})

	t.Run("rejects missing group claim with restricted OIDC access", func(t *testing.T) {
		t.Parallel()

		_, err := newExternalAuthorization(Config{
			Mode:          appkitauth.ModeOIDC,
			AllowedGroups: []string{"admins"},
		})

		require.ErrorContains(t, err, "oidc-group-claim")
	})

	t.Run("proxy permits verified identities without configured group headers", func(t *testing.T) {
		t.Parallel()

		policy, err := newExternalAuthorization(Config{
			Mode: appkitauth.ModeProxy,
		})
		require.NoError(t, err)
		assert.True(t, policy.permits(appkitauth.ExternalIdentity{}))
	})

	t.Run("disabled authentication does not need external policy", func(t *testing.T) {
		t.Parallel()

		policy, err := newExternalAuthorization(Config{
			Mode:          appkitauth.ModeNone,
			AllowedGroups: []string{""},
		})
		require.NoError(t, err)
		assert.Empty(t, policy.groups)
	})

	t.Run("local login does not need external policy", func(t *testing.T) {
		t.Parallel()

		policy, err := newExternalAuthorization(Config{Mode: appkitauth.ModeLocal})
		require.NoError(t, err)
		assert.Empty(t, policy.groups)
	})
}

func TestAuthorizeExternalDiagnostics(t *testing.T) {
	t.Parallel()

	t.Run("AuthorizeExternalDiagnostics", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer
		cfg := localConfig()
		cfg.Logger = slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		cfg.Mode = appkitauth.ModeOIDC
		cfg.LocalLogin = true
		cfg.OIDC.Issuer = "https://provider.example"
		cfg.OIDC.GroupClaim = "groups"
		cfg.AllowedGroups = []string{"admins"}
		service, err := New(t.Context(), cfg, authStore(t))
		require.NoError(t, err)

		_, err = service.authorizeExternal(t.Context(), appkitauth.ExternalIdentity{
			Issuer:  cfg.OIDC.Issuer,
			Subject: "private-subject",
			Groups:  []string{"private-group"},
		})

		require.ErrorIs(t, err, appkitauth.ErrForbidden)
		assert.Contains(t, logs.String(), `"auth_mode":"oidc"`)
		assert.Contains(t, logs.String(), `"reason":"group_mismatch"`)
		assert.NotContains(t, logs.String(), "private-subject")
		assert.NotContains(t, logs.String(), "private-group")

	})
}

func TestExternalRegistration(t *testing.T) {
	t.Parallel()

	t.Run("proxy registers an identity without group headers", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer
		cfg := localConfig()
		cfg.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
		cfg.Mode = appkitauth.ModeProxy
		cfg.Proxy = testProxyConfig()
		cfg.Proxy.GroupHeaders = nil
		cfg.AllowUserRegistration = true
		store := authStore(t)
		createInitialAdministratorErr := store.CreateInitialAdministrator(t.Context(), "founder", "hash")
		require.NoError(t, createInitialAdministratorErr)

		service, err := New(t.Context(), cfg, store)
		require.NoError(t, err)
		assert.Contains(t, logs.String(), `"level":"WARN"`)
		assert.Contains(t, logs.String(), `"event":"unrestricted_external_registration"`)
		assert.Contains(t, logs.String(), `"auth_mode":"proxy"`)

		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.RemoteAddr = "127.0.0.1:12345"
		request.Header.Set("X-Forwarded-User", "alice")
		user, err := service.Authenticate(request)
		require.NoError(t, err)
		assert.Equal(t, "alice", user.Name)
		assert.False(t, user.Local)

		_, err = store.LookupCredential(t.Context(), user.Name)
		require.ErrorIs(t, err, accounts.ErrNotFound)

		actual := strings.Count(logs.String(), `"event":"unrestricted_external_registration"`)
		assert.Equal(t, 1, actual)

		request.RemoteAddr = "198.51.100.10:12345"
		request.Header.Set("X-Forwarded-User", "untrusted")
		_, err = service.Authenticate(request)
		require.ErrorIs(t, err, appkitauth.ErrUnauthenticated)

		users, err := store.LocalUsers(t.Context())
		require.NoError(t, err)
		assert.Len(t, users, 2)
	})

	t.Run("OIDC registers a verified identity without a group claim", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer
		cfg := localConfig()
		cfg.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
		cfg.Mode = appkitauth.ModeOIDC
		cfg.OIDC.Issuer = "https://provider.example"
		cfg.LocalLogin = true
		cfg.AllowUserRegistration = true
		store := authStore(t)
		createInitialAdministratorErr := store.CreateInitialAdministrator(t.Context(), "founder", "hash")
		require.NoError(t, createInitialAdministratorErr)

		service, err := New(t.Context(), cfg, store)
		require.NoError(t, err)
		assert.Contains(t, logs.String(), `"event":"unrestricted_external_registration"`)
		assert.Contains(t, logs.String(), `"auth_mode":"oidc"`)

		user, err := service.authorizeExternal(t.Context(), appkitauth.ExternalIdentity{
			Issuer:   cfg.OIDC.Issuer,
			Subject:  "stable-subject",
			Username: "alice",
		})
		require.NoError(t, err)
		assert.Equal(t, "alice", user.Name)

		_, err = store.LookupCredential(t.Context(), user.Name)
		require.ErrorIs(t, err, accounts.ErrNotFound)
	})

	t.Run("registration disabled does not warn without groups", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer
		cfg := localConfig()
		cfg.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
		cfg.Mode = appkitauth.ModeProxy
		cfg.Proxy = testProxyConfig()
		cfg.LocalLogin = true
		_, err := New(t.Context(), cfg, authStore(t))

		require.NoError(t, err)
		assert.NotContains(t, logs.String(), "unrestricted_external_registration")
	})

	t.Run("local mode never warns about external registration", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer
		cfg := localConfig()
		cfg.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
		cfg.AllowUserRegistration = true
		_, err := New(t.Context(), cfg, authStore(t))

		require.NoError(t, err)
		assert.NotContains(t, logs.String(), "unrestricted_external_registration")
	})

	t.Run("eligible external identity is provisioned without a password", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer
		cfg := localConfig()
		cfg.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
		cfg.Mode = appkitauth.ModeOIDC
		cfg.LocalLogin = true
		cfg.AllowUserRegistration = true
		cfg.AllowedGroups = []string{"admins"}
		cfg.OIDC.Issuer = "https://provider.example"
		cfg.OIDC.GroupClaim = "groups"
		store := authStore(t)
		createInitialAdministratorErr := store.CreateInitialAdministrator(t.Context(), "founder", "hash")
		require.NoError(t, createInitialAdministratorErr)

		service, err := New(t.Context(), cfg, store)
		require.NoError(t, err)

		identity := appkitauth.ExternalIdentity{
			Issuer:   cfg.OIDC.Issuer,
			Subject:  "stable-subject",
			Username: "alice",
			Groups:   []string{"admins"},
		}
		user, err := service.authorizeExternal(t.Context(), identity)
		require.NoError(t, err)
		assert.Equal(t, "alice", user.Name)
		assert.False(t, user.Local)

		_, err = store.LookupCredential(t.Context(), user.Name)
		require.ErrorIs(t, err, accounts.ErrNotFound)
		assert.NotContains(t, logs.String(), "unrestricted_external_registration")
	})

	t.Run("ineligible external identity cannot register or request approval", func(t *testing.T) {
		t.Parallel()

		cfg := localConfig()
		cfg.Mode = appkitauth.ModeProxy
		cfg.Proxy = testProxyConfig()
		cfg.AllowUserRegistration = true
		cfg.AllowedGroups = []string{"admins"}
		store := authStore(t)
		createInitialAdministratorErr := store.CreateInitialAdministrator(t.Context(), "founder", "hash")
		require.NoError(t, createInitialAdministratorErr)

		service, err := New(t.Context(), cfg, store)
		require.NoError(t, err)

		_, err = service.authorizeExternal(t.Context(), appkitauth.ExternalIdentity{
			Issuer:   proxyIssuer,
			Subject:  "subject",
			Username: "alice",
			Groups:   []string{"readers"},
		})
		require.ErrorIs(t, err, appkitauth.ErrForbidden)

		users, err := store.LocalUsers(t.Context())
		require.NoError(t, err)
		assert.Len(t, users, 1)

		pending, err := service.Accounts.PendingIdentities(t.Context())
		require.NoError(t, err)
		assert.Empty(t, pending)
	})
}
