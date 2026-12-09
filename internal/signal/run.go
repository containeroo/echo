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
)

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
	default:
		return string(o)
	}
}

// RunReport represents one start or completion request.
type RunReport struct {
	// ID is the optional caller-supplied UUID, scoped to one signal.
	ID string
	// Action determines whether the execution starts or completes.
	Action RunAction
	// ExitCode records the optional numeric process result.
	ExitCode *int
	// FailureMessage contains an optional caller-supplied diagnostic for a failed report.
	FailureMessage string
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
	case "":
		r.Action = RunSuccess
	case "fail":
		r.Action = RunFailure
	default:
		code, err := strconv.Atoi(action)
		// Require canonical decimal paths; Atoi alone accepts signs and leading zeroes.
		if err != nil || code < 0 || code > 255 || strconv.Itoa(code) != action {
			return RunReport{}, ErrInvalidRun
		}
		r.ExitCode = &code
		r.Action = RunSuccess
		if code != 0 {
			r.Action = RunFailure
		}
	}
	return r, nil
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
	if r.Action != RunStart && r.Action != RunSuccess && r.Action != RunFailure {
		return ErrInvalidRun
	}
	if err := r.validateExitCode(); err != nil {
		return err
	}
	if r.FailureMessage != "" && r.Action != RunFailure {
		return ErrInvalidFailureMessage
	}
	return ValidateFailureMessage(r.FailureMessage)
}

// validateExitCode checks that a numeric result agrees with the report action.
func (r RunReport) validateExitCode() error {
	if r.ExitCode == nil {
		return nil
	}
	code := *r.ExitCode
	// Exit codes belong to completions only; zero must agree with success and nonzero with failure.
	if code < 0 || code > 255 || r.Action == RunStart || (code == 0) != (r.Action == RunSuccess) {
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
	// ReportExecution persists a start or completion.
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
	// Total counts completed, failed and timed-out executions.
	Total int64
	// Succeeded counts successful terminal executions.
	Succeeded int64
	// Measured counts completed executions with known runtime, excluding timeouts.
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

// RunPoint describes a measured execution for the runtime chart.
type RunPoint struct {
	// At is the completion timestamp.
	At time.Time
	// Duration is the measured runtime.
	Duration time.Duration
	// Outcome identifies the completion result.
	Outcome RunOutcome
	// X is the normalized horizontal chart position.
	X float64
	// Y is the normalized vertical chart position.
	Y float64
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

// ScaleRunPoints positions runtime measurements within a normalized chart viewport.
func ScaleRunPoints(points []RunPoint, from, until time.Time) {
	var peak time.Duration
	for _, p := range points {
		peak = max(peak, p.Duration)
	}
	// Keep denominators nonzero when the window or all measured runtimes are zero.
	window := float64(max(time.Nanosecond, until.Sub(from)))
	maximum := float64(max(time.Nanosecond, peak))
	for i := range points {
		p := &points[i]
		// Map the timestamp into the chart's horizontal bounds, clipping points outside the window.
		p.X = 10 + 580*float64(p.At.Sub(from))/window
		p.X = min(590, max(10, p.X))
		// SVG's vertical axis grows downwards, so longer runtimes move towards the top.
		p.Y = 110 - 100*float64(p.Duration)/maximum
	}
}

// ElapsedRuntime returns the age of the oldest running execution for the dashboard.
func (m Record) ElapsedRuntime(now time.Time) string {
	if m.RunningSince == nil {
		return "—"
	}
	return max(0, now.Sub(*m.RunningSince)).Round(time.Second).String()
}

// ChartMaximum returns the largest visible measured runtime for the chart axis.
func (h ExecutionHistory) ChartMaximum() time.Duration {
	var maximum time.Duration
	for _, point := range h.Points {
		maximum = max(maximum, point.Duration)
	}
	return maximum
}

// RuntimeChartLine returns the chronological polyline for a runtime chart.
func (h ExecutionHistory) RuntimeChartLine() string {
	var points []string
	for _, point := range h.Points {
		points = append(points, fmt.Sprintf("%.2f,%.2f", point.X, point.Y))
	}
	return strings.Join(points, " ")
}
