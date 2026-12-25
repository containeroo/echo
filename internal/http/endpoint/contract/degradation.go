package contract

import "github.com/containeroo/echo/internal/signal"

// DegradationPolicy parses the shared optional performance thresholds.
func DegradationPolicy(percent int, minimum string, consecutive int) (signal.DegradationPolicy, error) {
	absolute, err := DurationFromInput("degradation_minimum", minimum)
	if err != nil {
		return signal.DegradationPolicy{}, err
	}

	policy := signal.DegradationPolicy{
		Percent:     percent,
		Minimum:     absolute,
		Consecutive: consecutive,
	}

	return policy, policy.Validate()
}
