// Package protocol defines the shared Echo reporting contract.
package protocol

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ErrInvalidRun identifies a malformed execution report.
var ErrInvalidRun = errors.New("invalid run ID or exit code")

const (
	// PathReport selects structured metric reporting.
	PathReport = "report"
	// PathStart opens an execution.
	PathStart = "start"
	// PathHeartbeat reports liveness.
	PathHeartbeat = "heartbeat"
	// PathProgress reports explicit progress.
	PathProgress = "progress"
	// PathFail reports failure without an exit code.
	PathFail = "fail"
	// RunIDQuery identifies the correlation query parameter.
	RunIDQuery = "rid"
)

// RunAction identifies an incoming execution report.
type RunAction string

const (
	// RunStart opens an execution without reporting success.
	RunStart RunAction = PathStart
	// RunHeartbeat renews the liveness deadline of an existing execution.
	RunHeartbeat RunAction = PathHeartbeat
	// RunProgress records explicit progress and renews liveness and progress deadlines.
	RunProgress RunAction = PathProgress
	// RunSuccess completes an execution successfully.
	RunSuccess RunAction = "success"
	// RunFailure completes an execution unsuccessfully.
	RunFailure RunAction = "failure"
)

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
	// Metrics contains optional observations on success or failure.
	Metrics Metrics
	// ProgressMessage is optional bounded text supplied with an explicit progress report.
	ProgressMessage string
}

// ParseRunReport validates an action path and optional caller-supplied UUID.
func ParseRunReport(action, id string) (RunReport, error) {
	r := RunReport{ID: strings.ToLower(id)}
	if !validOptionalRunID(r.ID) {
		return RunReport{}, ErrInvalidRun
	}

	switch action {
	case PathStart:
		r.Action = RunStart
	case PathHeartbeat:
		r.Action = RunHeartbeat
	case PathProgress:
		r.Action = RunProgress
	case "":
		r.Action = RunSuccess
	case PathFail:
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

// MaxExitCode is the maximum numeric result accepted in a ping path.
const MaxExitCode = 255

// parseExitCode accepts canonical decimal paths rather than signs or leading zeroes.
func parseExitCode(action string) (int, error) {
	code, err := strconv.Atoi(action)
	if err != nil || !ValidExitCode(code) || strconv.Itoa(code) != action {
		return 0, ErrInvalidRun
	}

	return code, nil
}

// ValidExitCode checks the supported process exit-code range.
func ValidExitCode(code int) bool { return code >= 0 && code <= MaxExitCode }

// completionAction maps zero to success and nonzero to failure.
func completionAction(code int) RunAction {
	if code == 0 {
		return RunSuccess
	}
	return RunFailure
}

// Validate rejects inconsistent reports before storage or authentication side effects.
func (r RunReport) Validate() error {
	if !validOptionalRunID(r.ID) {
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

	if err := r.Metrics.Validate(r.Action); err != nil {
		return err
	}

	if err := r.validateExitCode(); err != nil {
		return err
	}

	return r.validateMessages()
}

// validateMessages rejects diagnostics attached to the wrong report action.
func (r RunReport) validateMessages() error {
	if r.FailureMessage != "" && r.Action != RunFailure {
		return ErrInvalidMessage
	}

	if r.ProgressMessage != "" && r.Action != RunProgress {
		return ErrInvalidMessage
	}

	if r.ExecutionSummary != "" && r.Action != RunSuccess {
		return ErrInvalidMessage
	}

	if err := ValidateMessage(r.ExecutionSummary); err != nil {
		return err
	}

	if err := ValidateMessage(r.ProgressMessage); err != nil {
		return err
	}

	if err := ValidateMessage(r.FailureMessage); err != nil {
		return err
	}

	return nil
}

// validateExitCode checks that a numeric result agrees with the report action.
func (r RunReport) validateExitCode() error {
	if r.ExitCode == nil {
		return nil
	}

	code := *r.ExitCode
	if !ValidExitCode(code) || r.Action != completionAction(code) {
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
