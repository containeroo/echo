package signal

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRuntimeBaseline(t *testing.T) {
	t.Parallel()

	t.Run("requires ten preceding measurements", func(t *testing.T) {
		t.Parallel()
		_, ready := RuntimeBaseline(make([]time.Duration, 9))
		assert.False(t, ready)
		baseline, ready := RuntimeBaseline([]time.Duration{30, 32, 29, 28, 31, 30, 30, 29, 32, 30})
		assert.True(t, ready)
		assert.Equal(t, 30*time.Nanosecond, baseline)
	})

	t.Run("takes the even median without modifying the samples", func(t *testing.T) {
		t.Parallel()
		samples := []time.Duration{30, 10, 20, 40, 50, 60, 70, 80, 90, 100}
		original := append([]time.Duration(nil), samples...)
		baseline, ready := RuntimeBaseline(samples)
		assert.True(t, ready)
		assert.Equal(t, 55*time.Nanosecond, baseline)
		assert.Equal(t, original, samples)
	})

	t.Run("uses the odd median", func(t *testing.T) {
		t.Parallel()
		baseline, ready := RuntimeBaseline([]time.Duration{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11})
		assert.True(t, ready)
		assert.Equal(t, 6*time.Nanosecond, baseline)
	})

	t.Run("ignores older measurements outside the rolling window", func(t *testing.T) {
		t.Parallel()
		samples := make([]time.Duration, 60)
		for i := range samples {
			samples[i] = time.Minute
			if i < RuntimeBaselineWindow {
				samples[i] = 30 * time.Second
			}
		}
		baseline, ready := RuntimeBaseline(samples)
		assert.True(t, ready)
		assert.Equal(t, 30*time.Second, baseline)
	})
}

func TestDegradationPolicy(t *testing.T) {
	t.Parallel()
	t.Run("both thresholds must be reached", func(t *testing.T) {
		t.Parallel()
		p := DegradationPolicy{Percent: 50, Minimum: 10 * time.Second}
		require.NoError(t, p.Validate())
		assert.False(t, p.Anomalous(44*time.Second, 30*time.Second))
		assert.True(t, p.Anomalous(45*time.Second, 30*time.Second))
		assert.False(t, p.Anomalous(8*time.Second, 2*time.Second))
		assert.True(t, p.Anomalous(12*time.Second, 2*time.Second))
		assert.False(t, p.Anomalous(29*time.Second, 30*time.Second))
	})
	t.Run("zero percent disables detection", func(t *testing.T) {
		t.Parallel()
		assert.False(t, (DegradationPolicy{}).Anomalous(time.Hour, time.Second))
		assert.Equal(t, 3, (DegradationPolicy{}).RequiredAnomalies())
	})
	t.Run("zero baseline still needs an actual increase", func(t *testing.T) {
		t.Parallel()
		p := DegradationPolicy{Percent: 50, Minimum: time.Second}
		assert.False(t, p.Anomalous(0, 0))
		assert.False(t, p.Anomalous(time.Millisecond, 0))
		assert.True(t, p.Anomalous(time.Second, 0))
	})
	t.Run("rejects percentage outside bounds", func(t *testing.T) {
		t.Parallel()
		assert.Error(t, (DegradationPolicy{Percent: -1}).Validate())
		assert.Error(t, (DegradationPolicy{Percent: MaxDegradationPercent + 1}).Validate())
	})
	t.Run("rejects negative absolute deviation", func(t *testing.T) {
		t.Parallel()
		assert.Error(t, (DegradationPolicy{Minimum: -time.Second}).Validate())
	})
	t.Run("rejects an unbounded streak", func(t *testing.T) {
		t.Parallel()
		assert.Error(t, (DegradationPolicy{Consecutive: MaxDegradationConsecutive + 1}).Validate())
		assert.Error(t, (DegradationPolicy{Consecutive: -1}).Validate())
	})
}

func TestDegradationState(t *testing.T) {
	t.Parallel()
	t.Run("consecutive anomalies notify once and normal runtime recovers once", func(t *testing.T) {
		t.Parallel()
		policy := DegradationPolicy{Percent: 50}
		var state DegradationState
		for i := 1; i < policy.RequiredAnomalies(); i++ {
			next, event := state.Observe(policy, true, 30*time.Second)
			state = next
			assert.Equal(t, i, state.Streak)
			assert.False(t, state.Active)
			assert.Empty(t, event)
		}
		state, event := state.Observe(policy, true, 30*time.Second)
		assert.True(t, state.Active)
		assert.Equal(t, 30*time.Second, state.Reference)
		assert.Equal(t, EventRuntimeDegraded, event)
		state, event = state.Observe(policy, true, time.Minute)
		assert.Equal(t, 30*time.Second, state.Reference)
		assert.Equal(t, policy.RequiredAnomalies(), state.Streak)
		assert.Empty(t, event)
		state, event = state.Observe(policy, false, 30*time.Second)
		assert.Equal(t, DegradationState{}, state)
		assert.Equal(t, EventRuntimeRecovered, event)
		state, event = state.Observe(policy, false, 30*time.Second)
		assert.Equal(t, DegradationState{}, state)
		assert.Empty(t, event)
	})
	t.Run("normal completion resets an unannounced streak", func(t *testing.T) {
		t.Parallel()
		policy := DegradationPolicy{Percent: 50, Consecutive: 2}
		state, event := (DegradationState{}).Observe(policy, true, 30*time.Second)
		assert.Empty(t, event)
		state, event = state.Observe(policy, false, 30*time.Second)
		assert.Equal(t, DegradationState{}, state)
		assert.Empty(t, event)
	})
}
