package signal

// ValidateExecutionLimits rejects negative limits and warnings at or after the hard runtime limit.
func (m Record) ValidateExecutionLimits() error {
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
	if err := validateMetrics(m.Metrics); err != nil {
		return err
	}
	return m.Degradation.Validate()
}
