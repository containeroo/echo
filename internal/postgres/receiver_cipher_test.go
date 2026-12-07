package postgres

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/signal"
)

func TestReceiverCipher(t *testing.T) {
	t.Parallel()

	t.Run("ReceiverCipher", func(t *testing.T) {
		t.Parallel()

		store, err := New(
			nil,
			"0123456789abcdef0123456789abcdef",
			testIconCatalog(t),
			maintenance.DefaultPolicy(),
			signal.DefaultRetryPolicy(),
		)
		require.NoError(t, err)

		r := signal.Receiver{
			ID:   "ops",
			Kind: "webhook",
			Settings: signal.ReceiverSettings{
				Method: "PATCH",
				Headers: map[string]string{
					"X-Team-Key": "sensitive value",
				},
				Title:  "{{ .SignalTitle }}",
				Body:   "{{ .Title }}",
				Preset: "slack-bot",
				PresetMetadata: &signal.PresetMetadata{
					Name: "Slack Bot",
					Vars: map[string]signal.VariableDefinition{
						"channel": {
							Label:    "Channel",
							Required: true,
							Order:    10,
						},
					},
				},
				Vars: map[string]string{
					"channel": "C123",
				},
				Response: signal.ResponseRule{
					StatusCodes: []int{200},
					JSON: &signal.ResponseJSON{
						Pointer:      "/ok",
						Equals:       json.RawMessage(`true`),
						ErrorPointer: "/error",
					},
				},
			},
		}
		first, err := store.sealReceiver(r)
		require.NoError(t, err)

		second, err := store.sealReceiver(r)
		require.NoError(t, err)
		require.NotEqual(t, first, second)
		require.False(t, bytes.Contains(first, []byte("sensitive value")))

		copy := signal.Receiver{ID: r.ID, Kind: r.Kind}
		require.NoError(t, store.openReceiver(&copy, first))
		require.Equal(t, r, copy)

		copy.ID = "another"
		require.Error(t, store.openReceiver(&copy, first))

		first[len(first)-1] ^= 1
		require.Error(t, store.openReceiver(&r, first))
		require.Error(t, store.openReceiver(&r, nil))

		_, err = New(
			nil,
			"",
			testIconCatalog(t),
			maintenance.DefaultPolicy(),
			signal.DefaultRetryPolicy(),
		)
		require.Error(t, err)

	})
}

func TestReceiverCipherKeyLength(t *testing.T) {
	t.Parallel()

	t.Run("reject AES-128 key", func(t *testing.T) {
		t.Parallel()
		_, err := receiverCipher(strings.Repeat("a", 16))
		require.ErrorContains(t, err, "must be exactly 32 bytes")
	})

	t.Run("reject AES-192 key", func(t *testing.T) {
		t.Parallel()
		_, err := receiverCipher(strings.Repeat("a", 24))
		require.ErrorContains(t, err, "must be exactly 32 bytes")
	})

	t.Run("accept AES-256 key", func(t *testing.T) {
		t.Parallel()
		_, err := receiverCipher(strings.Repeat("a", 32))
		require.NoError(t, err)
	})

	t.Run("reject old base64 format", func(t *testing.T) {
		t.Parallel()
		_, err := receiverCipher("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
		require.ErrorContains(t, err, "must be exactly 32 bytes")
	})
}
