package signal

import (
	"testing"

	"github.com/containeroo/echo/internal/secret"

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

func TestVariableSecrets(t *testing.T) {
	t.Parallel()

	t.Run("both receiver kinds expand variables without modifying stored values", func(t *testing.T) {
		t.Parallel()
		for _, kind := range []ReceiverKind{ReceiverWebhook, ReceiverEmail} {
			r := Receiver{
				Kind: kind,
				Settings: ReceiverSettings{
					Vars:  map[string]string{"token": "Bearer ${token}", "literal": "literal", "multiple": "${token}/${other}"},
					Title: "${not-expanded}",
					Body:  "${not-expanded}",
				},
			}
			names, err := ReceiverSecretNames(r)
			require.NoError(t, err)
			assert.Equal(t, map[string]struct{}{"token": {}, "other": {}}, names)
			resolved, err := ResolveReceiverSecrets(r, func(_, value string) (string, error) {
				return secret.Expand(value, func(name string) (string, error) {
					return map[string]string{"token": "${not-expanded}", "other": "second"}[name], nil
				})
			})
			require.NoError(t, err)
			assert.Equal(t, "Bearer ${not-expanded}", resolved.Settings.Vars["token"])
			assert.Equal(t, "${not-expanded}/second", resolved.Settings.Vars["multiple"])
			assert.Equal(t, "literal", resolved.Settings.Vars["literal"])
			assert.Equal(t, "Bearer ${token}", r.Settings.Vars["token"])
			assert.Equal(t, r.Settings.Title, resolved.Settings.Title)
			assert.Equal(t, r.Settings.Body, resolved.Settings.Body)
		}
	})

	t.Run("invalid custom variable references fail validation", func(t *testing.T) {
		t.Parallel()
		r := Receiver{Settings: ReceiverSettings{Vars: map[string]string{"token": "${env:PRIVATE}"}}}
		_, err := ReceiverSecretNames(r)
		require.ErrorIs(t, err, ErrInvalid)
		_, err = SampleReceiverSecrets(r)
		require.ErrorIs(t, err, ErrInvalid)
	})

	t.Run("typed preset variables are checked after expansion", func(t *testing.T) {
		t.Parallel()
		settings := ReceiverSettings{
			PresetMetadata: &PresetMetadata{
				Vars: map[string]VariableDefinition{
					"enabled": {Type: VariableBoolean, Required: true, Default: "${flag}"},
					"count":   {Type: VariableNumber, Required: true},
					"color":   {Type: VariableColor, Required: true},
					"mode":    {Type: VariableSelect, Required: true, Options: []VariableOption{{Value: "short", Label: "Short"}}},
				},
			},
			Vars: map[string]string{"enabled": "${flag}", "count": "${count}", "color": "${color}", "mode": "${mode}"},
		}
		require.NoError(t, ValidatePresetVariables(settings))
		sample, err := SampleReceiverSecrets(Receiver{Settings: settings})
		require.NoError(t, err)
		require.NoError(t, ValidateResolvedPresetVariables(sample.Settings))
		assert.Equal(t, "true", sample.Settings.Vars["enabled"])
		assert.Equal(t, "1", sample.Settings.Vars["count"])
		assert.Equal(t, "#000000", sample.Settings.Vars["color"])
		assert.Equal(t, "short", sample.Settings.Vars["mode"])
		assert.Equal(t, "${flag}", settings.Vars["enabled"])
		sample.Settings.Vars["count"] = "not-a-number"
		require.ErrorIs(t, ValidateResolvedPresetVariables(sample.Settings), ErrInvalid)
		settings.Vars["enabled"] = "${invalid"
		require.ErrorIs(t, ValidatePresetVariables(settings), ErrInvalid)
	})
}
