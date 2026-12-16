package fixture

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/containeroo/appkit/auth/local"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// adminFixture records bootstrap writes without opening a database.
type adminFixture struct {
	// required selects the fresh-database path.
	required bool
	// username records the created account.
	username string
	// hash records the stored bcrypt digest.
	hash string
}

func (f *adminFixture) SetupRequired(context.Context) (bool, error) { return f.required, nil }

func (f *adminFixture) CreateInitialAdministrator(_ context.Context, name, hash string) error {
	f.username, f.hash = name, hash
	return nil
}

func TestEnsureAdministrator(t *testing.T) {
	t.Parallel()

	t.Run("fresh database prints a usable random password", func(t *testing.T) {
		t.Parallel()
		fixture := &adminFixture{required: true}
		var output bytes.Buffer
		require.NoError(t, EnsureAdministrator(t.Context(), fixture, &output))
		assert.Equal(t, "admin", fixture.username)
		_, password, found := strings.Cut(output.String(), "Password: ")
		require.True(t, found)
		password = strings.TrimSpace(password)
		assert.Len(t, password, 16)
		require.NoError(t, local.VerifyPassword(fixture.hash, password))
		assert.NotEqual(t, password, fixture.hash)
	})

	t.Run("existing accounts never receive a new password", func(t *testing.T) {
		t.Parallel()
		fixture := &adminFixture{hash: "existing-hash"}
		var output bytes.Buffer
		require.NoError(t, EnsureAdministrator(t.Context(), fixture, &output))
		assert.Empty(t, fixture.username)
		assert.Equal(t, "existing-hash", fixture.hash)
		assert.NotContains(t, output.String(), "Password:")
	})
}
