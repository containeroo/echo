package signal

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPathIdentifier(t *testing.T) {
	t.Parallel()

	t.Run("signal", func(t *testing.T) {
		t.Parallel()

		record := Record{ID: "id", Slug: "backup"}
		assert.Equal(t, "backup", record.PathIdentifier())
		record.Slug = ""
		assert.Equal(t, "id", record.PathIdentifier())
	})

	t.Run("receiver", func(t *testing.T) {
		t.Parallel()

		receiver := Receiver{ID: "id", Slug: "ops"}
		assert.Equal(t, "ops", receiver.PathIdentifier())
		receiver.Slug = ""
		assert.Equal(t, "id", receiver.PathIdentifier())
	})

	t.Run("receiver metadata", func(t *testing.T) {
		t.Parallel()

		receiver := ReceiverMetadata{ID: "id", Slug: "ops"}
		assert.Equal(t, "ops", receiver.PathIdentifier())
		receiver.Slug = ""
		assert.Equal(t, "id", receiver.PathIdentifier())
	})

	t.Run("history entry", func(t *testing.T) {
		t.Parallel()

		entry := HistoryEntry{SignalID: "id", SignalSlug: "backup"}
		assert.Equal(t, "backup", entry.PathIdentifier())
		entry.SignalSlug = ""
		assert.Equal(t, "id", entry.PathIdentifier())
	})
}
