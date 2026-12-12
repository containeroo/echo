package cli

import (
	"os"
	"testing"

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
		require.Equal(t, []Role{RoleServer, RoleIngestion, RoleScheduler, RoleDispatcher, RoleMaintenance}, flags.Roles)
	})

	t.Run("comma-separated", func(t *testing.T) {
		flags, err := Parse(append(base, "--roles", "ingestion, dispatcher"), "test")
		require.NoError(t, err)
		require.Equal(t, []Role{RoleIngestion, RoleDispatcher}, flags.Roles)
	})

	t.Run("repeated", func(t *testing.T) {
		flags, err := Parse(append(base, "--roles", "server", "--roles", "ingestion"), "test")
		require.NoError(t, err)
		require.Equal(t, []Role{RoleServer, RoleIngestion}, flags.Roles)
	})

	t.Run("environment", func(t *testing.T) {
		t.Setenv("ECHO__ROLES", "scheduler,maintenance")
		flags, err := Parse(base, "test")
		require.NoError(t, err)
		require.Equal(t, []Role{RoleScheduler, RoleMaintenance}, flags.Roles)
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
