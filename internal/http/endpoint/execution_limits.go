package endpoint

import (
	"strings"
	"time"

	"github.com/containeroo/echo/internal/signal"
)

// executionLimits parses the optional monitoring limits shared by the browser and REST API.
func executionLimits(maximum, warning, heartbeat, progress string) (signal.Record, error) {
	var limits signal.Record
	var err error
	limits.MaxRuntime, err = durationFromInput("max_runtime", maximum)
	if err != nil {
		return signal.Record{}, err
	}
	limits.RuntimeWarning, err = durationFromInput("runtime_warning", warning)
	if err != nil {
		return signal.Record{}, err
	}
	limits.HeartbeatTimeout, err = durationFromInput("heartbeat_timeout", heartbeat)
	if err != nil {
		return signal.Record{}, err
	}
	limits.ProgressTimeout, err = durationFromInput("progress_timeout", progress)
	if err != nil {
		return signal.Record{}, err
	}
	return limits, limits.ValidateExecutionLimits()
}

// optionalDuration omits disabled limits from legacy REST responses.
func optionalDuration(value time.Duration) string {
	if value == 0 {
		return ""
	}
	return value.String()
}

// durationFromInput validates an optional duration with its own field name.
func durationFromInput(field, value string) (time.Duration, error) {
	if strings.TrimSpace(value) == "" {
		return 0, nil
	}
	duration, err := time.ParseDuration(strings.TrimSpace(value))
	if err != nil || duration < 0 {
		return 0, signal.InvalidField(field, "Enter a nonnegative duration such as 2h or 30m.")
	}
	return duration, nil
}
