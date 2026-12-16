package signal

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReceiverKind(t *testing.T) {
	t.Parallel()

	t.Run("recognizes supported adapters", func(t *testing.T) {
		t.Parallel()

		assert.True(t, ReceiverWebhook.Valid())
		assert.True(t, ReceiverEmail.Valid())
		assert.False(t, ReceiverKind("unknown").Valid())
		assert.False(t, ReceiverKind("").Valid())
	})
}

func TestEventKind(t *testing.T) {
	t.Parallel()

	t.Run("health transitions and runtime warnings trigger notifications", func(t *testing.T) {
		t.Parallel()

		assert.True(t, EventMissing.Notifies())
		assert.True(t, EventRestored.Notifies())
		assert.True(t, EventRuntimeWarning.Notifies())
		assert.True(t, EventRuntimeDegraded.Notifies())
		assert.True(t, EventRuntimeRecovered.Notifies())
		assert.False(t, EventRuntimeBaselineReset.Notifies())
		assert.False(t, EventStarted.Notifies())
		assert.False(t, EventPing.Notifies())
		assert.False(t, EventFailure.Notifies())
		assert.False(t, EventNotification.Notifies())
		assert.False(t, EventKind("unknown").Notifies())
	})

	t.Run("keeps the API representation unchanged", func(t *testing.T) {
		t.Parallel()

		encoded, err := json.Marshal(Event{Kind: EventRestored})
		require.NoError(t, err)
		assert.Contains(t, string(encoded), `"Kind":"restored"`)

		var event Event
		require.NoError(t, json.Unmarshal(encoded, &event))
		assert.Equal(t, EventRestored, event.Kind)
	})
}

func TestHistoryFilter(t *testing.T) {
	t.Parallel()

	t.Run("recognizes supported filters", func(t *testing.T) {
		t.Parallel()

		assert.True(t, HistorySignificant.Valid())
		assert.True(t, HistoryAll.Valid())
		assert.True(t, HistoryPings.Valid())
		assert.True(t, HistoryLifecycle.Valid())
		assert.True(t, HistoryNotifications.Valid())
		assert.False(t, HistoryFilter("unknown").Valid())
		assert.False(t, HistoryFilter("").Valid())
	})
}
