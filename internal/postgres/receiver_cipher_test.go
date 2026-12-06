package postgres

import (
	"bytes"
	"encoding/json"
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
			"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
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
