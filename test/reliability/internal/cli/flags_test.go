package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseFlags(t *testing.T) {
	t.Run("coverage mode", func(t *testing.T) {
		t.Setenv("ECHO_TEST_DATABASE_URL", "postgres://localhost/test")

		config, err := Parse([]string{"--coverage", "./internal/...", "./test/..."})
		require.NoError(t, err)
		assert.True(t, config.Coverage)
		assert.Equal(t, []string{"./internal/...", "./test/..."}, config.Packages)
		assert.Equal(t, "postgres://localhost/test", config.DatabaseURL)
	})

	t.Run("unexpected package", func(t *testing.T) {
		_, err := Parse([]string{"./internal/..."})
		require.Error(t, err)
	})

	t.Run("unknown flag", func(t *testing.T) {
		_, err := Parse([]string{"--unknown"})
		require.Error(t, err)
	})
}
