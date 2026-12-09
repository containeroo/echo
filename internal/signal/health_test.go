package signal

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestApplyHealth(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	expected := now.Add(-time.Second)

	t.Run("late within grace", func(t *testing.T) {
		t.Parallel()
		m := Record{Schedule: Schedule{GracePeriod: time.Minute}, FailureReason: "old failure"}
		m.ApplyHealth(HealthObservation{Now: now, Expected: &expected})
		assert.Equal(t, Active, m.Status)
		assert.True(t, m.Late)
		assert.Empty(t, m.FailureReason)
	})
	t.Run("persisted failure takes precedence over runtime", func(t *testing.T) {
		t.Parallel()
		m := Record{FailureReason: "Explicit failure report"}
		m.ApplyHealth(HealthObservation{Now: now, Expected: &expected, Alerting: true, RuntimeOverdue: true})
		assert.Equal(t, Missing, m.Status)
		assert.Equal(t, "Explicit failure report", m.FailureReason)
		assert.False(t, m.Late)
	})
	t.Run("paused overrides outstanding deadlines", func(t *testing.T) {
		t.Parallel()
		m := Record{PauseMode: "manual", FailureReason: "old failure"}
		m.ApplyHealth(HealthObservation{Now: now, Expected: &expected, Alerting: true, RuntimeOverdue: true})
		assert.Equal(t, Paused, m.Status)
		assert.Nil(t, m.NextExpected)
		assert.Empty(t, m.FailureReason)
	})
	t.Run("runtime takes precedence over schedule breach", func(t *testing.T) {
		t.Parallel()
		m := Record{}
		m.ApplyHealth(HealthObservation{Now: now, Expected: &expected, RuntimeOverdue: true})
		assert.Equal(t, Missing, m.Status)
		assert.Equal(t, "Runtime exceeded", m.FailureReason)
	})
	t.Run("waiting and missing schedule", func(t *testing.T) {
		t.Parallel()
		m := Record{}
		m.ApplyHealth(HealthObservation{Now: now})
		assert.Equal(t, Waiting, m.Status)
		m.ApplyHealth(HealthObservation{Now: now, Expected: &expected})
		assert.Equal(t, Missing, m.Status)
		assert.Equal(t, "Ping deadline exceeded", m.FailureReason)
	})
}
