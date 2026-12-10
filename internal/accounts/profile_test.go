package accounts

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestProfileLabel(t *testing.T) {
	t.Parallel()

	t.Run("user preference wins over provider metadata", func(t *testing.T) {
		t.Parallel()

		profile := Profile{
			Email:               "alice@example.test",
			DisplayName:         "Alice Provider",
			DisplayNameOverride: "Alice Preferred",
		}
		assert.Equal(t, "Alice Preferred", profile.Label("alice"))
	})

	t.Run("provider name wins over username", func(t *testing.T) {
		t.Parallel()

		profile := Profile{DisplayName: "Alice Provider"}
		assert.Equal(t, "Alice Provider", profile.Label("alice"))
	})

	t.Run("falls back to username then email", func(t *testing.T) {
		t.Parallel()

		profile := Profile{Email: "alice@example.test"}
		assert.Equal(t, "alice", profile.Label("alice"))
		assert.Equal(t, "alice@example.test", profile.Label(""))
		assert.Empty(t, (Profile{}).Label(""))
	})
}

func TestValidDisplayName(t *testing.T) {
	t.Parallel()

	t.Run("empty value resets the override", func(t *testing.T) {
		t.Parallel()

		assert.True(t, ValidDisplayName(""))
	})

	t.Run("limits Unicode code points rather than bytes", func(t *testing.T) {
		t.Parallel()

		assert.True(t, ValidDisplayName(strings.Repeat("é", MaxDisplayNameLength)))
		assert.False(t, ValidDisplayName(strings.Repeat("é", MaxDisplayNameLength+1)))
	})

	t.Run("rejects malformed UTF-8 and control characters", func(t *testing.T) {
		t.Parallel()

		assert.False(t, ValidDisplayName("Alice\xff"))
		assert.False(t, ValidDisplayName("Alice\nBob"))
		assert.False(t, ValidDisplayName("Alice\u0085Bob"))
	})
}
