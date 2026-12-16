package cli

import (
	"testing"
	"time"

	"github.com/containeroo/echo/test/internal/fixture"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseFlags(t *testing.T) {
	t.Run("existing Make environment", func(t *testing.T) {
		t.Setenv("DEMO_POSTGRES_PORT", "5432")
		t.Setenv("DEMO_MANAGEMENT_PORT", "8081")
		t.Setenv("DEMO_ENCRYPTION_KEY", "0123456789abcdef0123456789abcdef")
		t.Setenv("DEMO_RECEIVER_URL", "")
		t.Setenv("SEED_PROFILE", "large")
		t.Setenv("SEED_RANDOM_SEED", "18446744073709551615")
		t.Setenv("SEED_REFERENCE_TIME", "2026-12-16T09:00:00+01:00")

		config, err := Parse(nil)
		require.NoError(t, err)
		assert.Equal(t, 5432, config.PostgresPort)
		assert.Equal(t, fixture.Large, config.Options.Profile)
		assert.Equal(t, ^uint64(0), config.Options.Seed)
		assert.Equal(t, time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC), config.Options.Now)
		assert.Equal(t, "http://127.0.0.1:8081/healthz", config.Receiver.URL)
		assert.Equal(t, "GET", config.Receiver.Method)
	})

	t.Run("unknown flag", func(t *testing.T) {
		_, err := Parse([]string{"--unknown"})
		require.Error(t, err)
	})
}
