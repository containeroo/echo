package cli

import (
	"os"
	"testing"

	"github.com/containeroo/echo/internal/role"
	"github.com/stretchr/testify/require"
)

func TestRuntimeRoles(t *testing.T) {
	// Restore the caller's environment after exercising default and explicit role selection.
	t.Setenv("ECHO__ROLES", "")
	require.NoError(t, os.Unsetenv("ECHO__ROLES"))

	base := []string{"--receiver-encryption-key", testReceiverEncryptionKey, "--database-url", "postgres://localhost/echo"}

	t.Run("defaults", func(t *testing.T) {
		flags, err := Parse(base, "test")
		require.NoError(t, err)
		require.Equal(t, role.Set{role.Server, role.Ingestion, role.Scheduler, role.Dispatcher, role.Maintenance}, flags.Roles)
	})

	t.Run("comma-separated", func(t *testing.T) {
		flags, err := Parse(append(base, "--roles", "ingestion, dispatcher"), "test")
		require.NoError(t, err)
		require.Equal(t, role.Set{role.Ingestion, role.Dispatcher}, flags.Roles)
	})

	t.Run("repeated", func(t *testing.T) {
		flags, err := Parse(append(base, "--roles", "server", "--roles", "ingestion"), "test")
		require.NoError(t, err)
		require.Equal(t, role.Set{role.Server, role.Ingestion}, flags.Roles)
	})

	t.Run("environment", func(t *testing.T) {
		t.Setenv("ECHO__ROLES", "scheduler,maintenance")
		flags, err := Parse(base, "test")
		require.NoError(t, err)
		require.Equal(t, role.Set{role.Scheduler, role.Maintenance}, flags.Roles)
	})

	t.Run("duplicate comma-separated roles", func(t *testing.T) {
		_, err := Parse(append(base, "--roles", "server, server"), "test")
		require.ErrorContains(t, err, "duplicate elements at positions 1 and 2")
	})

	t.Run("duplicate repeated roles", func(t *testing.T) {
		_, err := Parse(append(base, "--roles", "server,ingestion", "--roles", "server"), "test")
		require.ErrorContains(t, err, "duplicate elements at positions 1 and 3")
	})

	t.Run("duplicate environment roles", func(t *testing.T) {
		t.Setenv("ECHO__ROLES", "scheduler,maintenance,scheduler")
		_, err := Parse(base, "test")
		require.ErrorContains(t, err, "duplicate elements at positions 1 and 3")
	})

	t.Run("invalid selections", func(t *testing.T) {
		for _, invalid := range []string{"", "server,", "unknown"} {
			_, err := Parse(append(base, "--roles", invalid), "test")
			require.Error(t, err, invalid)
		}
	})
}

func TestStatusRole(t *testing.T) {
	t.Setenv("ECHO__RECEIVER_ENCRYPTION_KEY", "")
	require.NoError(t, os.Unsetenv("ECHO__RECEIVER_ENCRYPTION_KEY"))
	base := []string{"--database-url", "postgres://localhost/echo"}

	t.Run("standalone needs no receiver key", func(t *testing.T) {
		f, err := Parse(append(base, "--roles=status"), "test")
		require.NoError(t, err)
		require.True(t, f.Roles.Only(role.Status))
		require.Equal(t, "127.0.0.1:8083", f.StatusListenAddress.String())
		require.Empty(t, f.StatusPublicURL)
	})

	t.Run("combined requires the receiver key", func(t *testing.T) {
		_, err := Parse(append(base, "--roles=server,status"), "test")
		require.ErrorContains(t, err, "receiver-encryption-key")
	})

	t.Run("server can advertise a separate status deployment", func(t *testing.T) {
		f, err := Parse(append(base, "--receiver-encryption-key", testReceiverEncryptionKey, "--roles=server", "--status-public-url=https://status.example.org"), "test")
		require.NoError(t, err)
		require.Equal(t, role.Set{role.Server}, f.Roles)
		require.Equal(t, "https://status.example.org", f.StatusPublicURL)
	})

	t.Run("reject invalid URL", func(t *testing.T) {
		_, err := Parse(append(base, "--roles=status", "--status-public-url=relative"), "test")
		require.Error(t, err)
	})
}
