package security

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerate(t *testing.T) {
	t.Parallel()

	t.Run("generates independent URL-safe 256-bit credentials", func(t *testing.T) {
		t.Parallel()

		first, err := Generate()
		require.NoError(t, err)

		second, err := Generate()
		require.NoError(t, err)
		assert.Len(t, first, 43)
		assert.True(t, ValidSecret(first))
		assert.NotEqual(t, first, second)
	})
}

func TestMatches(t *testing.T) {
	t.Parallel()

	t.Run("accepts matching digest", func(t *testing.T) {
		t.Parallel()

		token, err := Generate()
		require.NoError(t, err)
		assert.True(t, Matches(Digest(token), token))
		assert.False(t, Matches(Digest(token), ""))
		assert.False(t, Matches(Digest(token), "wrong"))
	})

	t.Run("allows unsecured signal", func(t *testing.T) {
		t.Parallel()

		assert.True(t, Matches(nil, ""))
	})
}

func TestValidSecret(t *testing.T) {
	t.Parallel()

	t.Run("rejects short secrets", func(t *testing.T) {
		t.Parallel()

		assert.False(t, ValidSecret("short"))
	})

	t.Run("rejects oversized secrets", func(t *testing.T) {
		t.Parallel()

		assert.False(t, ValidSecret(strings.Repeat("a", 257)))
	})

	t.Run("rejects whitespace", func(t *testing.T) {
		t.Parallel()

		assert.False(t, ValidSecret(strings.Repeat("a", 32)+"\n"))
	})

	t.Run("accepts URL-safe characters", func(t *testing.T) {
		t.Parallel()

		assert.True(t, ValidSecret(strings.Repeat("a-_1", 8)))
	})
}

func TestBearer(t *testing.T) {
	t.Parallel()

	t.Run("case insensitive scheme", func(t *testing.T) {
		t.Parallel()

		token, err := Generate()
		require.NoError(t, err)
		assert.Equal(t, token, Bearer([]string{"bearer " + token}))
	})

	t.Run("rejects multiple headers", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, Bearer([]string{"Bearer first", "Bearer second"}))
	})

	t.Run("rejects other schemes", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, Bearer([]string{"Basic example"}))
	})
}
