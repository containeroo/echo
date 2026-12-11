package bootstrap

import (
	"testing"
	"time"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/echo/internal/cli"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAuthenticationConfig(t *testing.T) {
	t.Parallel()

	t.Run("copies browser policy without aliasing group slice", func(t *testing.T) {
		t.Parallel()

		var flags cli.Flags
		flags.Authentication.Mode = appkitauth.ModeLocal
		flags.Authentication.SessionLifetime = time.Hour
		flags.Server.PublicURL = "https://echo.example.test"
		flags.Server.RoutePrefix = "/echo"
		flags.AllowedGroups = []string{"operators"}
		flags.SetupToken = "setup-token"
		cfg, err := authenticationConfig(flags)
		require.NoError(t, err)
		assert.Equal(t, appkitauth.ModeLocal, cfg.Mode)
		assert.Equal(t, time.Hour, cfg.SessionLifetime)
		assert.Equal(t, flags.Server.PublicURL, cfg.PublicURL)
		assert.Equal(t, flags.Server.RoutePrefix, cfg.RoutePrefix)
		assert.Equal(t, flags.SetupToken, cfg.SetupToken)
		flags.AllowedGroups[0] = "changed"
		assert.Equal(t, []string{"operators"}, cfg.AllowedGroups)
	})
}
