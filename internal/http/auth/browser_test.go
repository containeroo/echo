package auth

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
	"uuid"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/postgres"
	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testSetupToken authorizes bootstrap requests in authentication tests.
const testSetupToken = "long-test-setup-token-0123456789abcdef"

// authStore creates an isolated administrator store for authentication tests.
func authStore(t *testing.T) *postgres.Store {
	t.Helper()

	url := os.Getenv("ECHO_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set ECHO_TEST_DATABASE_URL to test PostgreSQL")
	}

	ctx := t.Context()
	pool, err := pgxpool.New(ctx, url)
	require.NoError(t, err)

	t.Cleanup(pool.Close)
	schema := pgx.Identifier{"auth_test_" + uuid.NewV7().String()}.Sanitize()
	_, err = pool.Exec(ctx, `
CREATE SCHEMA
`+schema)
	require.NoError(t, err)

	t.Cleanup(func() {
		_, err := pool.Exec(context.Background(), `
DROP SCHEMA
`+schema+`
CASCADE
`)
		require.NoError(t, err)
	})
	cfg, err := pgxpool.ParseConfig(url)
	require.NoError(t, err)

	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)

	store, err := postgres.New(
		db,
		"0123456789abcdef0123456789abcdef",
		testIconCatalog(t),
		maintenance.DefaultPolicy(),
		signal.DefaultRetryPolicy(),
	)
	require.NoError(t, err)

	t.Cleanup(store.Close)
	require.NoError(t, store.Migrate(ctx, testLogger()))
	return store
}

// testLogger discards authentication diagnostics unless a test explicitly captures them.
func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// localConfig supplies the deployment settings for password authentication tests.
func localConfig() Config {
	return Config{
		Logger:          testLogger(),
		PublicURL:       "http://127.0.0.1:8082",
		Mode:            appkitauth.ModeLocal,
		SessionLifetime: time.Hour,
		SetupToken:      testSetupToken,
	}
}

func TestNew(t *testing.T) {
	t.Parallel()

	t.Run("rejects unauthenticated mode", func(t *testing.T) {
		t.Parallel()

		mode := appkitauth.ModeNone
		cfg := localConfig()
		cfg.Mode = mode
		_, err := New(t.Context(), cfg, authStore(t))

		require.ErrorContains(t, err, "unauthenticated mode is not supported")
	})

	t.Run("rejects unknown mode", func(t *testing.T) {
		t.Parallel()

		mode := appkitauth.Mode("unsupported")
		cfg := localConfig()
		cfg.Mode = mode
		_, err := New(t.Context(), cfg, authStore(t))

		require.ErrorContains(t, err, "unsupported authentication mode")
	})

	t.Run("defaults to local mode", func(t *testing.T) {
		t.Parallel()

		service, err := New(t.Context(), localConfig(), authStore(t))
		require.NoError(t, err)
		assert.Equal(t, appkitauth.ModeLocal, service.Mode())
		assert.True(t, service.SetupRequired())
	})

	t.Run("requires a bootstrap token before initial local setup", func(t *testing.T) {
		t.Parallel()

		cfg := localConfig()
		cfg.SetupToken = ""
		_, err := New(t.Context(), cfg, authStore(t))

		require.ErrorContains(t, err, "setup-token")
	})

	t.Run("permits an existing local administrator without a setup token", func(t *testing.T) {
		t.Parallel()

		store := authStore(t)
		createInitialAdministratorErr := store.CreateInitialAdministrator(t.Context(), "admin", "hash")
		require.NoError(t, createInitialAdministratorErr)

		cfg := localConfig()
		cfg.SetupToken = ""
		_, err := New(t.Context(), cfg, store)
		require.NoError(t, err)
	})

	t.Run("registration permits ordinary users with initial recovery enabled", func(t *testing.T) {
		t.Parallel()

		cfg := localConfig()
		cfg.Mode = appkitauth.ModeProxy
		cfg.Proxy = testProxyConfig()
		cfg.AllowedGroups = []string{"admins"}
		cfg.AllowUserRegistration = true
		cfg.LocalLogin = true
		service, err := New(t.Context(), cfg, authStore(t))
		require.NoError(t, err)

		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/setup", nil)
		setupLocalErr := service.SetupLocal(
			response,
			request,
			testSetupToken,
			"founder",
			"correct-password",
		)
		require.NoError(t, setupLocalErr)
		cookies := response.Result().Cookies()
		require.Len(t, cookies, 1)
		assert.Equal(t, cookieName, cookies[0].Name)
		assert.False(t, service.SetupRequired())

		request.RemoteAddr = "127.0.0.1:12345"
		request.Header.Set("X-Forwarded-User", "alice")
		request.Header.Set("X-Forwarded-Groups", "admins")
		user, err := service.Authenticate(request)
		require.NoError(t, err)
		assert.Equal(t, "alice", user.Name)

		// The setup session takes precedence over the proxy identity.
		request.AddCookie(cookies[0])
		user, err = service.Authenticate(request)
		require.NoError(t, err)
		assert.Equal(t, "founder", user.Name)
		assert.True(t, user.Local)
	})

	t.Run("rejects fresh external setup without registration or recovery", func(t *testing.T) {
		t.Parallel()

		cfg := localConfig()
		cfg.Mode = appkitauth.ModeProxy
		cfg.Proxy = testProxyConfig()
		cfg.AllowedGroups = []string{"admins"}
		_, err := New(t.Context(), cfg, authStore(t))

		require.ErrorContains(t, err, "initial external setup requires --local-login")
	})

	t.Run("requires repository", func(t *testing.T) {
		t.Parallel()

		_, err := New(t.Context(), localConfig(), nil)

		require.ErrorContains(t, err, "repository")
	})
}

// setupRepoFixture isolates startup policy from PostgreSQL.
type setupRepoFixture struct {
	// Repository supplies the operations outside this fixture.
	Repository
	// required selects whether the setup flow is needed.
	required bool
	// err carries the operation's error for assertions.
	err error
	// calls tracks calls made by the code under test.
	calls int
}

// SetupRequired supplies the installation state used by authentication.
func (f *setupRepoFixture) SetupRequired(context.Context) (bool, error) {
	f.calls++
	return f.required, f.err
}

func TestNewSetupPolicy(t *testing.T) {
	t.Parallel()

	t.Run("minimum is measured in bytes", func(t *testing.T) {
		t.Parallel()

		cfg := localConfig()
		cfg.SetupToken = strings.Repeat("é", 16)
		s, err := New(t.Context(), cfg, &setupRepoFixture{required: true})
		require.NoError(t, err)
		assert.True(t, s.SetupRequired())
		cfg.SetupToken = strings.Repeat("a", 31)
		_, err = New(t.Context(), cfg, &setupRepoFixture{required: true})
		require.ErrorContains(t, err, "32 bytes")
	})

	t.Run("startup fails when setup state is unavailable", func(t *testing.T) {
		t.Parallel()

		failure := errors.New("database unavailable")
		_, err := New(t.Context(), localConfig(), &setupRepoFixture{err: failure})
		require.ErrorIs(t, err, failure)
	})

	t.Run("unsupported mode never queries setup", func(t *testing.T) {
		t.Parallel()

		cfg := localConfig()
		cfg.Mode = appkitauth.ModeNone
		repo := &setupRepoFixture{}
		_, err := New(t.Context(), cfg, repo)
		require.ErrorContains(t, err, "unauthenticated mode")
		assert.Zero(t, repo.calls)
	})

	t.Run("initialized local deployment needs no setup token", func(t *testing.T) {
		t.Parallel()

		cfg := localConfig()
		cfg.SetupToken = ""
		s, err := New(t.Context(), cfg, &setupRepoFixture{})
		require.NoError(t, err)
		assert.False(t, s.SetupRequired())
		assert.True(t, s.LocalLoginEnabled())
	})
}
