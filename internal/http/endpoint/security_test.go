package endpoint

import (
	"net/url"
	"testing"

	"github.com/containeroo/echo/internal/security"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSigningKeyFromForm(t *testing.T) {
	t.Parallel()

	t.Run("missing action defaults to disabled", func(t *testing.T) {
		t.Parallel()

		key, err := signingKeyFromForm(url.Values{})
		require.NoError(t, err)
		assert.Empty(t, key)
	})

	t.Run("disabled ignores submitted custom key", func(t *testing.T) {
		t.Parallel()

		key, err := signingKeyFromForm(url.Values{"key_action": {"disabled"}, "signing_key": {"stale"}})
		require.NoError(t, err)
		assert.Empty(t, key)
	})

	t.Run("keep delegates to persistence", func(t *testing.T) {
		t.Parallel()

		key, err := signingKeyFromForm(url.Values{"key_action": {"keep"}})
		require.NoError(t, err)
		assert.Empty(t, key)
	})

	t.Run("generates independent keys", func(t *testing.T) {
		t.Parallel()

		form := url.Values{"key_action": {"generate"}}
		a, err := signingKeyFromForm(form)
		require.NoError(t, err)

		b, err := signingKeyFromForm(form)
		require.NoError(t, err)
		assert.True(t, security.ValidSecret(a))
		assert.True(t, security.ValidSecret(b))
		assert.NotEqual(t, a, b)
	})

	t.Run("accepts valid custom key", func(t *testing.T) {
		t.Parallel()

		custom := "custom-signing-key-0123456789abcdef"
		key, err := signingKeyFromForm(url.Values{"key_action": {"custom"}, "signing_key": {custom}})
		require.NoError(t, err)
		assert.Equal(t, custom, key)
	})

	t.Run("accepts named signing key references", func(t *testing.T) {
		t.Parallel()

		key, err := signingKeyFromForm(url.Values{
			"key_action":  {"custom"},
			"signing_key": {"${signing-key}"},
		})
		require.NoError(t, err)
		assert.Equal(t, "${signing-key}", key)
	})

	t.Run("rejects direct environment signing key references", func(t *testing.T) {
		t.Parallel()

		_, err := signingKeyFromForm(url.Values{"key_action": {"custom"}, "signing_key": {"${env:HOME}"}})
		require.Error(t, err)
	})

	t.Run("rejects invalid custom key", func(t *testing.T) {
		t.Parallel()

		_, err := signingKeyFromForm(url.Values{"key_action": {"custom"}, "signing_key": {"short"}})
		require.Error(t, err)
	})

	t.Run("rejects unknown action", func(t *testing.T) {
		t.Parallel()

		_, err := signingKeyFromForm(url.Values{"key_action": {"unknown"}})
		require.Error(t, err)
	})
}
