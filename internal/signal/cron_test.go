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

func TestValidateScheduleGuardClauses(t *testing.T) {
	t.Parallel()

	t.Run("grace period checked first", func(t *testing.T) {
		t.Parallel()

		schedule := Schedule{Cron: "invalid", GracePeriod: -time.Second}
		err := schedule.Validate()
		var field *FieldError
		require.ErrorAs(t, err, &field)
		assert.Equal(t, "grace-period", field.Field)
	})

	t.Run("interval must be positive", func(t *testing.T) {
		t.Parallel()

		err := (Schedule{}).Validate()
		var field *FieldError
		require.ErrorAs(t, err, &field)
		assert.Equal(t, "every", field.Field)
	})

	t.Run("cron does not require an interval", func(t *testing.T) {
		t.Parallel()

		schedule := Schedule{Cron: "*/5 * * * *", Timezone: "UTC"}
		assert.NoError(t, schedule.Validate())
	})

	t.Run("rejects interval mixed with cron", func(t *testing.T) {
		t.Parallel()

		schedule := Schedule{
			Cron:          "*/5 * * * *",
			Timezone:      "UTC",
			ExpectedEvery: time.Minute,
		}
		var field *FieldError
		require.ErrorAs(t, schedule.Validate(), &field)
		assert.Equal(t, "every", field.Field)
	})
}

func BenchmarkCronReuse(b *testing.B) {
	s := Schedule{Cron: "0 8 * * *", Timezone: "Europe/Zurich"}
	now := time.Now()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := s.NextCron(now); err != nil {
			b.Fatal(err)
		}
	}
}
