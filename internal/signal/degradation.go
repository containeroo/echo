package signal

import (
	"slices"
	"time"
)

const (
	// RuntimeBaselineWindow bounds the number of preceding successful measurements.
	RuntimeBaselineWindow = 30
	// RuntimeBaselineMinimum is the minimum number of samples required for detection.
	RuntimeBaselineMinimum = 10
	// DefaultDegradationConsecutive is the default alert streak length.
	DefaultDegradationConsecutive = 3
	// MaxDegradationPercent bounds the configured relative increase.
	MaxDegradationPercent = 10_000
	// MaxDegradationConsecutive bounds the configured alert confirmation streak.
	MaxDegradationConsecutive = 30
)

// DegradationPolicy configures completed-runtime anomaly detection independently of health.
type DegradationPolicy struct {
	// Percent is the required percentage increase over the baseline; zero disables detection.
	Percent int
	// Minimum is the additional absolute increase required, in addition to Percent.
	Minimum time.Duration
	// Consecutive is the number of anomalous successes needed to alert; zero uses the default.
	Consecutive int
}

// Validate checks the bounds of a degradation policy even when detection is disabled.
func (p DegradationPolicy) Validate() error {
	if p.Percent < 0 || p.Percent > MaxDegradationPercent {
		return InvalidField("degradation_percent", "Enter a percentage between 0 and 10000 (0 disables detection).")
	}
	if p.Minimum < 0 {
		return InvalidField("degradation_minimum", "Minimum runtime increase must be zero or greater.")
	}
	if p.Consecutive < 0 || p.Consecutive > MaxDegradationConsecutive {
		return InvalidField("degradation_consecutive", "Enter 1–30 consecutive anomalies, or 0 for the default of 3.")
	}
	return nil
}

// Enabled reports whether completed runtimes should be evaluated.
func (p DegradationPolicy) Enabled() bool { return p.Percent > 0 }

// RequiredAnomalies returns the effective consecutive-anomaly threshold.
func (p DegradationPolicy) RequiredAnomalies() int {
	if p.Consecutive == 0 {
		return DefaultDegradationConsecutive
	}
	return p.Consecutive
}

// RuntimeBaseline computes the median of up to thirty preceding samples, newest first.
func RuntimeBaseline(samples []time.Duration) (time.Duration, bool) {
	if len(samples) < RuntimeBaselineMinimum {
		return 0, false
	}
	// The repository returns newest first. Do not reorder the caller's samples.
	ordered := slices.Clone(samples[:min(len(samples), RuntimeBaselineWindow)])
	slices.Sort(ordered)
	middle := len(ordered) / 2
	if len(ordered)%2 != 0 {
		return ordered[middle], true
	}
	lower, upper := ordered[middle-1], ordered[middle]
	return lower + (upper-lower)/2, true
}

// Anomalous reports whether a measured completion exceeds both configured thresholds.
func (p DegradationPolicy) Anomalous(runtime, baseline time.Duration) bool {
	if !p.Enabled() || runtime <= baseline {
		return false
	}
	increase := runtime - baseline
	return increase >= p.Minimum && float64(increase)*100 >= float64(baseline)*float64(p.Percent)
}

// DegradationState tracks a streak and the independently latched runtime warning.
type DegradationState struct {
	// Streak counts consecutive anomalous measured successful completions.
	Streak int
	// Active reports whether degradation has been announced.
	Active bool
	// Reference is the median held from the first anomaly until a normal completion.
	Reference time.Duration
}

// Observe updates the streak and returns a notification kind only on a transition.
func (s DegradationState) Observe(policy DegradationPolicy, anomalous bool, baseline time.Duration) (DegradationState, EventKind) {
	if !anomalous {
		if s.Active {
			return DegradationState{}, EventRuntimeRecovered
		}
		return DegradationState{}, ""
	}
	if s.Streak == 0 {
		s.Reference = baseline
	}
	s.Streak = min(s.Streak+1, policy.RequiredAnomalies())
	if !s.Active && s.Streak >= policy.RequiredAnomalies() {
		s.Active = true
		return s, EventRuntimeDegraded
	}
	return s, ""
}
