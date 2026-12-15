package endpoint

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/containeroo/echo/internal/signal"
)

// degradationPolicy parses the shared optional performance thresholds.
func degradationPolicy(percent int, minimum string, consecutive int) (signal.DegradationPolicy, error) {
	absolute, err := durationFromInput("degradation_minimum", minimum)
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

// degradationFromForm reads the optional browser performance settings.
func degradationFromForm(form url.Values) (signal.DegradationPolicy, error) {
	percent, err := optionalDegradationInteger(form, "degradation_percent")
	if err != nil {
		return signal.DegradationPolicy{}, err
	}
	consecutive, err := optionalDegradationInteger(form, "degradation_consecutive")
	if err != nil {
		return signal.DegradationPolicy{}, err
	}
	return degradationPolicy(percent, form.Get("degradation_minimum"), consecutive)
}

// optionalDegradationInteger parses blank inputs as zero without swallowing malformed values.
func optionalDegradationInteger(form url.Values, field string) (int, error) {
	value := strings.TrimSpace(form.Get(field))
	if value == "" {
		return 0, nil
	}
	number, err := strconv.Atoi(value)
	if err != nil {
		return 0, signal.InvalidField(field, "Enter a whole number.")
	}
	return number, nil
}
