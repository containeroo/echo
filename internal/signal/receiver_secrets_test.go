package signal

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReceiverSecretNames(t *testing.T) {
	t.Parallel()

	t.Run("webhook collects supported fields only", func(t *testing.T) {
		t.Parallel()

		r := Receiver{
			Kind: "webhook",
			Settings: ReceiverSettings{
				URL:        "${url}",
				SigningKey: "${key}",
				Headers: map[string]string{
					"Authorization": "Bearer ${token}",
					"X-Token":       "${token}",
				},
				Body: "${not-expanded}",
			},
		}
		names, err := ReceiverSecretNames(r)
		require.NoError(t, err)
		assert.Equal(
			t,
			map[string]struct{}{
				"url":   {},
				"key":   {},
				"token": {},
			},
			names,
		)
	})

	t.Run("email supports authentication fields only", func(t *testing.T) {
		t.Parallel()

		r := Receiver{
			Kind: "email",
			Settings: ReceiverSettings{
				User:     "${user}",
				Password: "${password}",
				Title:    "${ignored}",
			},
		}
		names, err := ReceiverSecretNames(r)
		require.NoError(t, err)
		assert.Equal(t, map[string]struct{}{"user": {}, "password": {}}, names)
	})

	t.Run("raw external references are invalid", func(t *testing.T) {
		t.Parallel()

		_, err := ReceiverSecretNames(Receiver{
			Kind: "webhook",
			Settings: ReceiverSettings{
				URL: "https://example.org/${file:/etc/passwd}",
			},
		})
		require.ErrorIs(t, err, ErrInvalid)
	})
}

func TestSampleReceiverSecrets(t *testing.T) {
	t.Parallel()

	t.Run("samples validate whole URL and signing references without altering originals", func(t *testing.T) {
		t.Parallel()

		r := Receiver{
			Kind: "webhook",
			Settings: ReceiverSettings{
				URL:        "${url}",
				SigningKey: "${key}",
				Headers: map[string]string{
					"Authorization": "Bearer ${token}",
				},
			},
		}
		sample, err := SampleReceiverSecrets(r)
		require.NoError(t, err)
		assert.Equal(t, "https://example.org/webhook", sample.Settings.URL)
		assert.Len(t, sample.Settings.SigningKey, 32)
		assert.Equal(t, "Bearer secret-value", sample.Settings.Headers["Authorization"])
		assert.Equal(t, "Bearer ${token}", r.Settings.Headers["Authorization"])
		assert.Equal(t, "${url}", r.Settings.URL)
	})

	t.Run("samples support URL fragments", func(t *testing.T) {
		t.Parallel()

		sample, err := SampleReceiverSecrets(Receiver{
			Kind: "webhook",
			Settings: ReceiverSettings{
				URL: "https://example.org/${path}",
			},
		})
		require.NoError(t, err)
		assert.Equal(t, "https://example.org/secret-value", sample.Settings.URL)
	})
}
