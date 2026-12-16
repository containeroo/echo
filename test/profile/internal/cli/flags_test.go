package cli

import (
	"strings"
	"testing"

	"github.com/containeroo/echo/test/internal/profile/protocol"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParse(t *testing.T) {
	t.Setenv("ECHO_PROFILE__LISTEN_ADDRESS", "")
	t.Setenv("ECHO_PROFILE__MODE", "heap")
	t.Setenv("ECHO_PROFILE__TOKEN", strings.Repeat("a", 32))

	t.Run("explicit listener", func(t *testing.T) {
		t.Setenv("ECHO_PROFILE__LISTEN_ADDRESS", "127.0.0.1:6060")

		flags, err := Parse()
		require.NoError(t, err)
		assert.Equal(t, protocol.ModeHeap, flags.Mode)
		assert.Equal(t, "127.0.0.1:6060", flags.Address.String())
		assert.Len(t, flags.Token, 32)
	})

	t.Run("loopback default accepts benchmark token", func(t *testing.T) {
		t.Setenv("ECHO_PROFILE__TOKEN", strings.Repeat("a", 64))

		flags, err := Parse()
		require.NoError(t, err)
		assert.Equal(t, "127.0.0.1:6060", flags.Address.String())
	})

	t.Run("disabled", func(t *testing.T) {
		t.Setenv("ECHO_PROFILE__MODE", "")
		t.Setenv("ECHO_PROFILE__TOKEN", "")

		flags, err := Parse()
		require.NoError(t, err)
		assert.Empty(t, flags.Mode)
	})

	t.Run("rejects missing token", func(t *testing.T) {
		t.Setenv("ECHO_PROFILE__TOKEN", "")

		_, err := Parse()
		require.Error(t, err)
	})

	t.Run("rejects short token", func(t *testing.T) {
		t.Setenv("ECHO_PROFILE__TOKEN", strings.Repeat("a", 31))

		_, err := Parse()
		require.Error(t, err)
	})

	t.Run("rejects unknown mode", func(t *testing.T) {
		t.Setenv("ECHO_PROFILE__MODE", "invalid")

		_, err := Parse()
		require.Error(t, err)
	})

	t.Run("rejects missing mode", func(t *testing.T) {
		t.Setenv("ECHO_PROFILE__MODE", "")

		_, err := Parse()
		require.Error(t, err)
	})

	t.Run("rejects invalid listener", func(t *testing.T) {
		t.Setenv("ECHO_PROFILE__LISTEN_ADDRESS", "invalid")

		_, err := Parse()
		require.Error(t, err)
	})
}
