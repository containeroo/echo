package bootstrap

import (
	"testing"

	"github.com/containeroo/echo/internal/role"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRoleReadiness(t *testing.T) {
	t.Parallel()

	t.Run("server does not depend on background workers", func(t *testing.T) {
		t.Parallel()
		var r roleReadiness
		roles := role.Set{role.Server}
		require.NoError(t, r.check(roles))
	})

	t.Run("ingestion does not depend on background workers", func(t *testing.T) {
		t.Parallel()
		var r roleReadiness
		roles := role.Set{role.Ingestion}
		require.NoError(t, r.check(roles))
	})

	t.Run("scheduler checks only scheduler availability", func(t *testing.T) {
		t.Parallel()
		var r roleReadiness
		roles := role.Set{role.Scheduler}
		require.ErrorContains(t, r.check(roles), "scheduler")
		r.scheduler.Store(true)
		require.NoError(t, r.check(roles))
	})

	t.Run("dispatcher checks only dispatcher availability", func(t *testing.T) {
		t.Parallel()
		var r roleReadiness
		roles := role.Set{role.Dispatcher}
		require.ErrorContains(t, r.check(roles), "dispatcher")
		r.dispatcher.Store(true)
		require.NoError(t, r.check(roles))
	})

	t.Run("maintenance checks only maintenance availability", func(t *testing.T) {
		t.Parallel()
		var r roleReadiness
		roles := role.Set{role.Maintenance}
		require.ErrorContains(t, r.check(roles), "maintenance")
		r.maintenance.Store(true)
		require.NoError(t, r.check(roles))
	})

	t.Run("combined process requires every enabled worker", func(t *testing.T) {
		t.Parallel()
		var r roleReadiness
		roles := role.Set{
			role.Server,
			role.Ingestion,
			role.Scheduler,
			role.Dispatcher,
			role.Maintenance,
		}
		require.ErrorContains(t, r.check(roles), "scheduler")
		r.scheduler.Store(true)
		require.ErrorContains(t, r.check(roles), "dispatcher")
		r.dispatcher.Store(true)
		require.ErrorContains(t, r.check(roles), "maintenance")
		r.maintenance.Store(true)
		require.NoError(t, r.check(roles))

		r.dispatcher.Store(false)
		assert.ErrorContains(t, r.check(roles), "dispatcher")
		r.dispatcher.Store(true)
		assert.NoError(t, r.check(roles))
	})
}
