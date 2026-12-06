package signal

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNextCron(t *testing.T) {
	t.Parallel()

	after := time.Date(2026, 3, 23, 7, 12, 0, 0, time.UTC)

	t.Run("weekly schedule follows daylight saving", func(t *testing.T) {
		t.Parallel()

		s := Schedule{Cron: "0 8 * * 1", Timezone: "Europe/Zurich"}
		next, err := s.NextCron(after)
		require.NoError(t, err)

		expected := time.Date(2026, 3, 30, 6, 0, 0, 0, time.UTC)
		assert.Equal(t, expected, next.UTC())
	})

	t.Run("quarter hour schedule", func(t *testing.T) {
		t.Parallel()

		s := Schedule{Cron: "*/15 * * * *", Timezone: "Europe/Zurich"}
		next, err := s.NextCron(after)
		require.NoError(t, err)
		assert.Equal(t, after.Add(3*time.Minute), next.UTC())
	})

	t.Run("rejects impossible schedule", func(t *testing.T) {
		t.Parallel()

		s := Schedule{Cron: "0 8 31 2 *", Timezone: "Europe/Zurich"}
		_, err := s.NextCron(after)
		assert.Error(t, err)
	})
}
