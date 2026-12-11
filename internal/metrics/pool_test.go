package metrics

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRegisterPool(t *testing.T) {
	t.Parallel()
	t.Run("collects idle pool stats without acquiring a connection", func(t *testing.T) {
		t.Parallel()
		config, err := pgxpool.ParseConfig("postgres://postgres:test@127.0.0.1:5432/postgres?sslmode=disable")
		require.NoError(t, err)
		config.MaxConns = 7
		config.MinConns = 0
		config.MinIdleConns = 0
		pool, err := pgxpool.NewWithConfig(t.Context(), config)
		require.NoError(t, err)
		defer pool.Close()
		r := NewRegistry(true, "test", nil)
		r.RegisterPool(pool.Stat)
		output := scrape(t, r)
		assert.Contains(t, output, "echo_db_pool_max_connections 7")
		assert.Contains(t, output, `echo_db_pool_connections{state="acquired"} 0`)
		assert.Contains(t, output, "echo_db_pool_acquires_total 0")
		assert.Contains(t, output, "echo_db_pool_acquire_duration_seconds_total 0")
		assert.Contains(t, output, "echo_db_pool_empty_acquires_total 0")
		assert.Contains(t, output, "echo_db_pool_empty_acquire_wait_seconds_total 0")
		assert.Contains(t, output, "echo_db_pool_canceled_acquires_total 0")
	})
	t.Run("disabled registry never reads stats", func(t *testing.T) {
		t.Parallel()
		r := NewRegistry(false, "test", nil)
		r.RegisterPool(func() *pgxpool.Stat { panic("unexpected pool stats read") })
		assert.Nil(t, r.registry)
	})
}
