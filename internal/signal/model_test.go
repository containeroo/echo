package signal

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPingPath(t *testing.T) {
	t.Parallel()

	t.Run("default path uses permanent ID", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "/ping/uuid", Record{ID: "uuid"}.PingPath())
	})

	t.Run("custom alias is preferred without replacing ID", func(t *testing.T) {
		t.Parallel()

		m := Record{ID: "uuid", PingAlias: "nightly-backup"}

		assert.Equal(t, "/ping/nightly-backup", m.PingPath())
		assert.Equal(t, "uuid", m.ID)
	})
}
