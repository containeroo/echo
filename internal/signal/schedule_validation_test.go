package signal

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
		schedule := Schedule{Cron: "*/5 * * * *", Timezone: "UTC", ExpectedEvery: time.Minute}
		var field *FieldError
		require.ErrorAs(t, schedule.Validate(), &field)
		assert.Equal(t, "every", field.Field)
	})
}
