package signal

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestStatusDue(t *testing.T) {
	t.Parallel()

	first := time.Date(2026, 3, 23, 7, 12, 0, 0, time.UTC)
	s := Schedule{ExpectedEvery: time.Minute, GracePeriod: time.Second}
	expected := first.Add(s.ExpectedEvery)

	t.Run("waiting before first ping", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, Waiting, s.StatusDue(nil, first.Add(24*time.Hour)))
	})

	t.Run("active at first ping", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, Active, s.StatusDue(&expected, first))
	})

	t.Run("active at expected time within grace", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, Active, s.StatusDue(&expected, first.Add(time.Minute)))
	})

	t.Run("active until grace expires", func(t *testing.T) {
		t.Parallel()

		status := s.StatusDue(&expected, first.Add(time.Minute+time.Second-time.Nanosecond))
		assert.Equal(t, Active, status)
	})

	t.Run("missing at grace expiry", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, Missing, s.StatusDue(&expected, first.Add(time.Minute+time.Second)))
	})

	t.Run("missing at deadline without grace", func(t *testing.T) {
		t.Parallel()

		status := (Schedule{ExpectedEvery: time.Minute}).StatusDue(&expected, first.Add(time.Minute))
		assert.Equal(t, Missing, status)
	})
}

func TestApplyHealth(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	expected := now.Add(-time.Second)

	t.Run("late within grace", func(t *testing.T) {
		t.Parallel()

		m := Record{
			GracePeriod:   time.Minute,
			FailureReason: "old failure",
		}
		m.ApplyHealth(HealthObservation{Now: now, Expected: &expected})
		assert.Equal(t, Active, m.Status)
		assert.True(t, m.Late)
		assert.Empty(t, m.FailureReason)
	})

	t.Run("persisted failure takes precedence over runtime", func(t *testing.T) {
		t.Parallel()

		m := Record{FailureReason: "Explicit failure report"}
		m.ApplyHealth(HealthObservation{
			Now:            now,
			Expected:       &expected,
			Alerting:       true,
			RuntimeOverdue: true,
		})
		assert.Equal(t, Missing, m.Status)
		assert.Equal(t, "Explicit failure report", m.FailureReason)
		assert.False(t, m.Late)
	})

	t.Run("paused overrides outstanding deadlines", func(t *testing.T) {
		t.Parallel()

		m := Record{
			PauseMode:     "manual",
			FailureReason: "old failure"}
		m.ApplyHealth(HealthObservation{
			Now:            now,
			Expected:       &expected,
			Alerting:       true,
			RuntimeOverdue: true,
		})
		assert.Equal(t, Paused, m.Status)
		assert.Nil(t, m.NextExpected)
		assert.Empty(t, m.FailureReason)
	})

	t.Run("runtime takes precedence over schedule breach", func(t *testing.T) {
		t.Parallel()

		m := Record{}
		m.ApplyHealth(HealthObservation{
			Now:            now,
			Expected:       &expected,
			RuntimeOverdue: true,
		})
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

	t.Run("healthy observation clears stale failure and late flag", func(t *testing.T) {
		t.Parallel()

		next := now.Add(time.Minute)
		record := Record{
			Status:        Missing,
			Late:          true,
			FailureReason: "old failure",
		}
		record.ApplyHealth(HealthObservation{Now: now, Expected: &next})
		assert.Equal(t, Active, record.Status)
		assert.Equal(t, now, record.ObservedAt)
		assert.Equal(t, &next, record.NextExpected)
		assert.False(t, record.Late)
		assert.Empty(t, record.FailureReason)
	})
}

func TestApplyHealthDeadlineBoundary(t *testing.T) {
	t.Parallel()

	expected := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	schedule := Schedule{GracePeriod: time.Minute}
	deadline := expected.Add(schedule.GracePeriod)

	t.Run("late one nanosecond before deadline", func(t *testing.T) {
		t.Parallel()

		record := Record{Schedule: schedule}
		record.ApplyHealth(HealthObservation{Now: deadline.Add(-time.Nanosecond), Expected: &expected})
		assert.Equal(t, Active, record.Status)
		assert.True(t, record.Late)
		assert.Empty(t, record.FailureReason)
	})

	t.Run("missing at exact deadline", func(t *testing.T) {
		t.Parallel()

		record := Record{Schedule: schedule, Late: true}
		record.ApplyHealth(HealthObservation{Now: deadline, Expected: &expected})
		assert.Equal(t, Missing, record.Status)
		assert.False(t, record.Late)
		assert.Equal(t, "Ping deadline exceeded", record.FailureReason)
	})

	t.Run("missing one nanosecond after deadline", func(t *testing.T) {
		t.Parallel()

		record := Record{Schedule: schedule}
		record.ApplyHealth(HealthObservation{Now: deadline.Add(time.Nanosecond), Expected: &expected})
		assert.Equal(t, Missing, record.Status)
		assert.False(t, record.Late)
	})

	t.Run("zero grace expires at expected time", func(t *testing.T) {
		t.Parallel()

		record := Record{}
		record.ApplyHealth(HealthObservation{Now: expected, Expected: &expected})
		assert.Equal(t, Missing, record.Status)
		assert.False(t, record.Late)
	})
}

func TestApplyHealthPreservesRuntimeState(t *testing.T) {
	t.Parallel()

	runtime := RuntimeState{RunningCount: 2, SlowCount: 1, RuntimeDegraded: true}
	record := Record{RuntimeState: runtime}
	record.ApplyHealth(HealthObservation{Now: time.Now(), Alerting: true})

	assert.Equal(t, Missing, record.Status)
	assert.Equal(t, runtime, record.RuntimeState)
}
