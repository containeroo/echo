package signal

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ErrInvalidRun identifies a malformed execution report.
var ErrInvalidRun = errors.New("invalid run ID or exit code")

// RunAction identifies an incoming execution report.
type RunAction string

const (
	// RunStart opens an execution without reporting success.
	RunStart RunAction = "start"
	// RunHeartbeat renews the liveness deadline of an existing execution.
	RunHeartbeat RunAction = "heartbeat"
	// RunProgress records explicit progress and renews liveness and progress deadlines.
	RunProgress RunAction = "progress"
	// RunSuccess completes an execution successfully.
	RunSuccess RunAction = "success"
	// RunFailure completes an execution unsuccessfully.
	RunFailure RunAction = "failure"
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

// IsUpdate reports whether the action updates a running execution without completing it.
func (a RunAction) IsUpdate() bool { return a == RunHeartbeat || a == RunProgress }

// RunReport represents one start, liveness, progress or completion request.
type RunReport struct {
	// ID is the optional caller-supplied UUID, scoped to one signal.
	ID string
	// Action determines how the execution is updated.
	Action RunAction
	// ExitCode records the optional numeric process result.
	ExitCode *int
	// FailureMessage contains an optional caller-supplied diagnostic for a failed report.
	FailureMessage string
	// ExecutionSummary contains optional bounded text for a successful completion.
	ExecutionSummary string
	// ProgressMessage is optional bounded text supplied with an explicit progress report.
	ProgressMessage string
}

// ParseRunReport validates an action path and optional caller-supplied UUID.
func ParseRunReport(action, id string) (RunReport, error) {
	r := RunReport{ID: strings.ToLower(id)}
	if !validRunID(r.ID) {
		return RunReport{}, ErrInvalidRun
	}
	switch action {
	case "start":
		r.Action = RunStart
	case "heartbeat":
		r.Action = RunHeartbeat
	case "progress":
		r.Action = RunProgress
	case "":
		r.Action = RunSuccess
	case "fail":
		r.Action = RunFailure
	default:
		code, err := parseExitCode(action)
		if err != nil {
			return RunReport{}, err
		}
		r.ExitCode = &code
		r.Action = completionAction(code)
	}
	if err := r.Validate(); err != nil {
		return RunReport{}, err
	}
	return r, nil
}

// maxExitCode is the maximum numeric result accepted in a ping path.
const maxExitCode = 255

// parseExitCode accepts canonical decimal paths rather than signs or leading zeroes.
func parseExitCode(action string) (int, error) {
	code, err := strconv.Atoi(action)
	if err != nil || !validExitCode(code) || strconv.Itoa(code) != action {
		return 0, ErrInvalidRun
	}
	return code, nil
}

// validExitCode checks the supported process exit-code range.
func validExitCode(code int) bool { return code >= 0 && code <= maxExitCode }

// completionAction maps zero to success and nonzero to failure.
func completionAction(code int) RunAction {
	if code == 0 {
		return RunSuccess
	}
	return RunFailure
}

// validRunID accepts an empty or canonical UUID without adding a UUID dependency.
func validRunID(id string) bool {
	if id == "" {
		return true
	}
	if len(id) != 36 || id[8] != '-' || id[13] != '-' || id[18] != '-' || id[23] != '-' {
		return false
	}
	// Decoding exactly 16 bytes also rejects extra separators beyond the four required positions.
	b, err := hex.DecodeString(strings.ReplaceAll(id, "-", ""))
	return err == nil && len(b) == 16
}

// Validate rejects inconsistent reports before storage or authentication side effects.
func (r RunReport) Validate() error {
	if !validRunID(r.ID) {
		return ErrInvalidRun
	}
	switch r.Action {
	case RunHeartbeat, RunProgress:
		if r.ID == "" {
			return ErrInvalidRun
		}
	case RunStart, RunSuccess, RunFailure:
	default:
		return ErrInvalidRun
	}
	if err := r.validateExitCode(); err != nil {
		return err
	}
	if r.FailureMessage != "" && r.Action != RunFailure {
		return ErrInvalidFailureMessage
	}
	if r.ProgressMessage != "" && r.Action != RunProgress {
		return ErrInvalidFailureMessage
	}
	if r.ExecutionSummary != "" && r.Action != RunSuccess {
		return ErrInvalidFailureMessage
	}
	if err := ValidateFailureMessage(r.ExecutionSummary); err != nil {
		return err
	}
	if err := ValidateFailureMessage(r.ProgressMessage); err != nil {
		return err
	}
	return ValidateFailureMessage(r.FailureMessage)
}

// validateExitCode checks that a numeric result agrees with the report action.
func (r RunReport) validateExitCode() error {
	if r.ExitCode == nil {
		return nil
	}
	code := *r.ExitCode
	if !validExitCode(code) || r.Action != completionAction(code) {
		return ErrInvalidRun
	}
	return nil
}

// FailureReason describes a failed completion without including caller-controlled text.
func (r RunReport) FailureReason() string {
	if r.ExitCode != nil {
		return fmt.Sprintf("Non-zero exit code (%d)", *r.ExitCode)
	}
	return "Explicit failure report"
}

// ExecutionReporter accepts correlated execution reports.
type ExecutionReporter interface {
	// ReportExecution persists an execution report.
	ReportExecution(context.Context, string, string, RunReport) error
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
		return 0, ErrInvalidRun
	}
}

// ElapsedRuntime returns the age of the oldest running execution for the dashboard.
func (m Record) ElapsedRuntime(now time.Time) string {
	if m.RunningSince == nil {
		return "—"
	}
	return max(0, now.Sub(*m.RunningSince)).Round(time.Second).String()
}
