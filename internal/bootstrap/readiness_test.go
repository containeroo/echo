package bootstrap

import (
	"testing"

	"github.com/containeroo/echo/internal/cli"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRoleReadiness(t *testing.T) {
	t.Parallel()

	t.Run("server does not depend on background workers", func(t *testing.T) {
		t.Parallel()
		r := roleReadiness{roles: []cli.Role{cli.RoleServer}}
		require.NoError(t, r.check())
	})

	t.Run("ingestion does not depend on background workers", func(t *testing.T) {
		t.Parallel()
		r := roleReadiness{roles: []cli.Role{cli.RoleIngestion}}
		require.NoError(t, r.check())
	})

	t.Run("scheduler checks only scheduler availability", func(t *testing.T) {
		t.Parallel()
		r := roleReadiness{roles: []cli.Role{cli.RoleScheduler}}
		require.ErrorContains(t, r.check(), "scheduler")
		r.scheduler.Store(true)
		require.NoError(t, r.check())
	})

	t.Run("dispatcher checks only dispatcher availability", func(t *testing.T) {
		t.Parallel()
		r := roleReadiness{roles: []cli.Role{cli.RoleDispatcher}}
		require.ErrorContains(t, r.check(), "dispatcher")
		r.dispatcher.Store(true)
		require.NoError(t, r.check())
	})

	t.Run("maintenance checks only maintenance availability", func(t *testing.T) {
		t.Parallel()
		r := roleReadiness{roles: []cli.Role{cli.RoleMaintenance}}
		require.ErrorContains(t, r.check(), "maintenance")
		r.maintenance.Store(true)
		require.NoError(t, r.check())
	})

	t.Run("combined process requires every enabled worker", func(t *testing.T) {
		t.Parallel()
		r := roleReadiness{roles: []cli.Role{
			cli.RoleServer,
			cli.RoleIngestion,
			cli.RoleScheduler,
			cli.RoleDispatcher,
			cli.RoleMaintenance,
		}}
		require.ErrorContains(t, r.check(), "scheduler")
		r.scheduler.Store(true)
		require.ErrorContains(t, r.check(), "dispatcher")
		r.dispatcher.Store(true)
		require.ErrorContains(t, r.check(), "maintenance")
		r.maintenance.Store(true)
		require.NoError(t, r.check())

		r.dispatcher.Store(false)
		assert.ErrorContains(t, r.check(), "dispatcher")
		r.dispatcher.Store(true)
		assert.NoError(t, r.check())
	})
}
