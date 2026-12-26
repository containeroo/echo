package contract

import (
	"strings"
	"time"

	"github.com/containeroo/echo/internal/signal"
)

// ExecutionLimits parses the optional monitoring limits shared by the browser and REST API.
func ExecutionLimits(maximum, warning, heartbeat, progress string) (signal.ExecutionLimits, error) {
	var limits signal.ExecutionLimits
	var err error

	limits.MaxRuntime, err = DurationFromInput("max_runtime", maximum)
	if err != nil {
		return signal.ExecutionLimits{}, err
	}

	limits.RuntimeWarning, err = DurationFromInput("runtime_warning", warning)
	if err != nil {
		return signal.ExecutionLimits{}, err
	}

	limits.HeartbeatTimeout, err = DurationFromInput("heartbeat_timeout", heartbeat)
	if err != nil {
		return signal.ExecutionLimits{}, err
	}

	limits.ProgressTimeout, err = DurationFromInput("progress_timeout", progress)
	if err != nil {
		return signal.ExecutionLimits{}, err
	}

	return limits, limits.Validate()
}

// OptionalDuration omits disabled limits from REST responses.
func OptionalDuration(value time.Duration) string {
	if value == 0 {
		return ""
	}
	return value.String()
}

// DurationFromInput validates an optional duration with its own field name.
func DurationFromInput(field, value string) (time.Duration, error) {
	if strings.TrimSpace(value) == "" {
		return 0, nil
	}

	duration, err := time.ParseDuration(strings.TrimSpace(value))
	if err != nil || duration < 0 {
		return 0, signal.InvalidField(field, "Enter a nonnegative duration such as 2h or 30m.")
	}

	return duration, nil
}
