package endpoint

import (
	"encoding/json"
	"testing"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReceiverAPIView(t *testing.T) {
	t.Parallel()

	t.Run("receiver response omits all delivery settings", func(t *testing.T) {
		t.Parallel()

		r := signal.ReceiverMetadata{Name: "Slack"}
		encoded, err := json.Marshal(receiverView(r))
		require.NoError(t, err)
		assert.NotContains(t, string(encoded), "private")
		assert.NotContains(t, string(encoded), "settings")

		expectedJSON := `{"id":"","group_id":"","global":true,"name":"Slack","description":"","kind":"","icon":"","skip_missing":false,"skip_restored":false}`
		assert.JSONEq(t, expectedJSON, string(encoded))
	})
}

func TestReceiverSettingsInput(t *testing.T) {
	t.Parallel()

	t.Run("accepts typed response rules and custom variables", func(t *testing.T) {
		t.Parallel()

		var input receiverSettingsInput
		decodeErr := json.Unmarshal(
			[]byte(`{"title":"{{ .SignalTitle }}","vars":{"channel":"C123"},"response":{"json":{"pointer":"/ok","equals":true,"error_pointer":"/error"}}}`),
			&input,
		)
		require.NoError(t, decodeErr)
		assert.Equal(t, "C123", input.Vars["channel"])
		assert.Equal(t, "{{ .SignalTitle }}", input.Title)
		require.NoError(t, input.Response.Rule().Evaluate(200, []byte(`{"ok":true}`)))
		require.Error(t, input.Response.Rule().Evaluate(200, []byte(`{"ok":false}`)))
	})
}
