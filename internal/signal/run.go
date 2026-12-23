package signal

import (
	"context"
	"time"

	"github.com/containeroo/echo/pkg/protocol"
)

// RunOutcome describes a persisted execution result.
type RunOutcome string

const (
	// RunRunning identifies an unfinished execution.
	RunRunning RunOutcome = "running"
	// RunSucceeded identifies a successful execution.
	RunSucceeded RunOutcome = "success"
	// RunFailed identifies a failed execution.
	RunFailed RunOutcome = "failed"
	// RunTimedOut identifies an execution whose runtime deadline expired.
	RunTimedOut RunOutcome = "timed_out"
	// RunStalled identifies an execution whose heartbeat or progress deadline expired.
	RunStalled RunOutcome = "stalled"
)

// IsExpired identifies terminal executions without a measured completion.
func (o RunOutcome) IsExpired() bool { return o == RunTimedOut || o == RunStalled }

// Label returns the display name of a run outcome.
func (o RunOutcome) Label() string {
	switch o {
	case RunRunning:
		return "Running"
	case RunSucceeded:
		return "Success"
	case RunFailed:
		return "Failed"
	case RunTimedOut:
		return "Timed out"
	case RunStalled:
		return "Stalled"
	default:
		return string(o)
	}
}

// ExecutionReporter accepts correlated execution reports.
type ExecutionReporter interface {
	// ReportExecution persists an execution report.
	ReportExecution(context.Context, string, string, protocol.RunReport) error
}

// Run describes a retained execution or an uncorrelated completion.
type Run struct {
	// ID identifies the execution row independently of the caller's ID.
	ID int64
	// RunID is the optional caller-supplied UUID.
	RunID string
	// StartedAt is nil when only a completion was received.
	StartedAt *time.Time
	// FinishedAt is nil while the execution is running.
	FinishedAt *time.Time
	// Deadline snapshots the maximum runtime at the start of the execution.
	Deadline *time.Time
	// ExitCode is nil for non-numeric or timed-out reports.
	ExitCode *int
	// Outcome identifies the execution state.
	Outcome RunOutcome
	// FailureMessage is the optional retained diagnostic for a failed execution.
	FailureMessage string
	// ExecutionSummary contains optional bounded text for a successful completion.
	ExecutionSummary string
	// WarningDeadline snapshots the runtime warning threshold at execution start.
	WarningDeadline *time.Time
	// WarnedAt records the warning threshold crossing, if one was emitted.
	WarnedAt *time.Time
	// LastHeartbeatAt is the latest explicit liveness or progress report.
	LastHeartbeatAt *time.Time
	// LastProgressAt is the latest explicit progress report.
	LastProgressAt *time.Time
	// HeartbeatDeadline is the next liveness deadline, if enabled.
	HeartbeatDeadline *time.Time
	// ProgressDeadline is the next explicit progress deadline, if enabled.
	ProgressDeadline *time.Time
	// ProgressMessage stores only the latest non-empty progress message.
	ProgressMessage string
	// RuntimeBaseline is the rolling or held comparison median used to evaluate this completion.
	RuntimeBaseline *time.Duration
	// RuntimeAnomaly flags a completion above the configured performance thresholds.
	RuntimeAnomaly bool
	// TimeoutReason distinguishes runtime, heartbeat and progress expiry.
	TimeoutReason string
}

// Duration returns measured runtime or current elapsed time when a start was received.
func (r Run) Duration(now time.Time) string {
	if r.StartedAt == nil {
		return "—"
	}

	end := now
	if r.FinishedAt != nil {
		end = *r.FinishedAt
	}

	return max(0, end.Sub(*r.StartedAt)).Round(time.Millisecond).String()
}

// RunStatistics summarizes terminal executions within a selected time window.
type RunStatistics struct {
	// Total counts all terminal executions, including stalls and timeouts.
	Total int64
	// Succeeded counts successful terminal executions.
	Succeeded int64
	// Measured counts completed executions with known runtime, excluding stalls and timeouts.
	Measured int64
	// Average is the mean measured runtime.
	Average time.Duration
	// Median is the 50th percentile measured runtime.
	Median time.Duration
	// P95 is the 95th percentile measured runtime.
	P95 time.Duration
	// Minimum is the shortest measured runtime.
	Minimum time.Duration
	// Maximum is the longest measured runtime.
	Maximum time.Duration
}

// SuccessRate returns the percentage of terminal executions that succeeded.
func (s RunStatistics) SuccessRate() float64 {
	if s.Total == 0 {
		return 0
	}

	return 100 * float64(s.Succeeded) / float64(s.Total)
}

// RunPoint describes a measured execution independently of its presentation.
type RunPoint struct {
	// At is the completion timestamp.
	At time.Time
	// Duration is the measured runtime.
	Duration time.Duration
	// Outcome identifies the completion result.
	Outcome RunOutcome
	// RuntimeBaseline is the recorded comparison median, if available.
	RuntimeBaseline *time.Duration
	// RuntimeAnomaly identifies a slower-than-expected measured success.
	RuntimeAnomaly bool
}

// ExecutionHistory contains bounded execution rows and whole-window statistics.
type ExecutionHistory struct {
	// Now is the reference time for elapsed runtimes.
	Now time.Time
	// Range selects a rolling time window.
	Range string
	// Runs contains recent terminal executions and running executions.
	Runs []Run
	// Statistics summarizes all retained terminal executions in the range.
	Statistics RunStatistics
	// Points contains recent measured durations ordered chronologically.
	Points []RunPoint
}

// ExecutionQueries reads authorized execution history and statistics.
type ExecutionQueries interface {
	// MetricHistory returns measurements within the authorized group.
	MetricHistory(context.Context, string) ([]MetricSeries, error)
	// ExecutionHistory reads the selected statistics window.
	ExecutionHistory(context.Context, string, string) (ExecutionHistory, error)
}

// ExecutionWindow maps the supported rolling statistics windows to durations.
func ExecutionWindow(window string) (time.Duration, error) {
	switch window {
	case "24h":
		return 24 * time.Hour, nil
	case "7d":
		return 7 * 24 * time.Hour, nil
	case "", "30d":
		return 30 * 24 * time.Hour, nil
	default:
		return 0, protocol.ErrInvalidRun
	}
}

// ElapsedRuntime returns the age of the oldest running execution for the dashboard.
func (m Record) ElapsedRuntime(now time.Time) string {
	if m.RunningSince == nil {
		return "—"
	}

	return max(0, now.Sub(*m.RunningSince)).Round(time.Second).String()
}
