package signal

import "time"

// ExecutionLimits defines the time limits for one run. Zero disables a limit.
type ExecutionLimits struct {
	// MaxRuntime limits time between a start and completion; zero disables runtime deadlines.
	MaxRuntime time.Duration
	// RuntimeWarning triggers a non-failing warning once per running execution.
	RuntimeWarning time.Duration
	// HeartbeatTimeout limits the time without an execution liveness report.
	HeartbeatTimeout time.Duration
	// ProgressTimeout limits the time without an explicit execution progress report.
	ProgressTimeout time.Duration
}

// Validate rejects negative limits and warnings at or after the hard runtime limit.
func (m ExecutionLimits) Validate() error {
	if m.MaxRuntime < 0 {
		return InvalidField("max_runtime", "Maximum runtime must be zero or greater.")
	}
	if m.RuntimeWarning < 0 || (m.MaxRuntime > 0 && m.RuntimeWarning >= m.MaxRuntime) {
		return InvalidField("runtime_warning", "Runtime warning must be nonnegative and below maximum runtime when configured.")
	}
	if m.HeartbeatTimeout < 0 {
		return InvalidField("heartbeat_timeout", "Heartbeat timeout must be zero or greater.")
	}
	if m.ProgressTimeout < 0 {
		return InvalidField("progress_timeout", "Progress timeout must be zero or greater.")
	}
	return nil
}

// ValidateMonitoring checks time limits, metric definitions and degradation thresholds.
func (m Record) ValidateMonitoring() error {
	limits := ExecutionLimits{
		MaxRuntime:       m.MaxRuntime,
		RuntimeWarning:   m.RuntimeWarning,
		HeartbeatTimeout: m.HeartbeatTimeout,
		ProgressTimeout:  m.ProgressTimeout,
	}
	if err := limits.Validate(); err != nil {
		return err
	}

	if err := validateMetrics(m.Metrics); err != nil {
		return err
	}
	return m.Degradation.Validate()
}
