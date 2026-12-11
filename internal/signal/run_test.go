package signal

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseRunReport(t *testing.T) {
	t.Parallel()

	t.Run("start with UUID", func(t *testing.T) {
		t.Parallel()

		r, err := ParseRunReport("start", "A0000000-0000-4000-8000-000000000001")
		require.NoError(t, err)
		assert.Equal(t, RunStart, r.Action)
		assert.Equal(t, "a0000000-0000-4000-8000-000000000001", r.ID)
		assert.Nil(t, r.ExitCode)
	})

	t.Run("rejects a compact UUID", func(t *testing.T) {
		t.Parallel()

		_, err := ParseRunReport("start", "a0000000000040008000000000000001")
		assert.ErrorIs(t, err, ErrInvalidRun)
	})

	t.Run("zero exit code", func(t *testing.T) {
		t.Parallel()

		r, err := ParseRunReport("0", "")
		require.NoError(t, err)
		require.NotNil(t, r.ExitCode)
		assert.Zero(t, *r.ExitCode)
		assert.Equal(t, RunSuccess, r.Action)
	})

	t.Run("nonzero exit code", func(t *testing.T) {
		t.Parallel()

		r, err := ParseRunReport("255", "")
		require.NoError(t, err)
		require.NotNil(t, r.ExitCode)
		assert.Equal(t, 255, *r.ExitCode)
		assert.Equal(t, RunFailure, r.Action)
		assert.Equal(t, "Non-zero exit code (255)", r.FailureReason())
	})

	t.Run("malformed report", func(t *testing.T) {
		t.Parallel()

		_, err := ParseRunReport("256", "")
		assert.ErrorIs(t, err, ErrInvalidRun)
		_, err = ParseRunReport("-1", "")
		assert.ErrorIs(t, err, ErrInvalidRun)
		_, err = ParseRunReport("01", "")
		assert.ErrorIs(t, err, ErrInvalidRun)
		_, err = ParseRunReport("start", "not-a-uuid")
		assert.ErrorIs(t, err, ErrInvalidRun)
		_, err = ParseRunReport("start", "z0000000-0000-4000-8000-000000000001")
		assert.ErrorIs(t, err, ErrInvalidRun)
		assert.ErrorIs(t, (RunReport{Action: RunStart, ExitCode: new(int)}).Validate(), ErrInvalidRun)
	})
}

func TestRunStatistics(t *testing.T) {
	t.Parallel()

	t.Run("success rate and missing runtime", func(t *testing.T) {
		t.Parallel()

		assert.Zero(t, (RunStatistics{}).SuccessRate())
		assert.Equal(t, 75.0, (RunStatistics{Total: 4, Succeeded: 3}).SuccessRate())
		assert.Equal(t, "—", (Run{}).Duration(time.Now()))
	})

	t.Run("time windows", func(t *testing.T) {
		t.Parallel()

		window, err := ExecutionWindow("7d")
		require.NoError(t, err)
		assert.Equal(t, 7*24*time.Hour, window)
		_, err = ExecutionWindow("1y")
		assert.ErrorIs(t, err, ErrInvalidRun)
	})
}

func TestRunReportValidate(t *testing.T) {
	t.Parallel()

	t.Run("failure only", func(t *testing.T) {
		t.Parallel()

		assert.NoError(t, (RunReport{Action: RunFailure, FailureMessage: "Disk full"}).Validate())
		assert.ErrorIs(t, (RunReport{Action: RunStart, FailureMessage: "Disk full"}).Validate(), ErrInvalidFailureMessage)
		assert.ErrorIs(t, (RunReport{Action: RunSuccess, FailureMessage: "Disk full"}).Validate(), ErrInvalidFailureMessage)
	})

	t.Run("numeric results agree with the completion action", func(t *testing.T) {
		t.Parallel()

		zero, nonzero := 0, 7
		assert.NoError(t, (RunReport{Action: RunSuccess, ExitCode: &zero}).Validate())
		assert.NoError(t, (RunReport{Action: RunFailure, ExitCode: &nonzero}).Validate())
		assert.ErrorIs(t, (RunReport{Action: RunFailure, ExitCode: &zero}).Validate(), ErrInvalidRun)
		assert.ErrorIs(t, (RunReport{Action: RunSuccess, ExitCode: &nonzero}).Validate(), ErrInvalidRun)
	})

	t.Run("rejects exit codes outside the accepted range", func(t *testing.T) {
		t.Parallel()

		negative, tooLarge := -1, 256
		assert.ErrorIs(t, (RunReport{Action: RunFailure, ExitCode: &negative}).Validate(), ErrInvalidRun)
		assert.ErrorIs(t, (RunReport{Action: RunFailure, ExitCode: &tooLarge}).Validate(), ErrInvalidRun)
	})
}

func TestRunUpdates(t *testing.T) {
	t.Parallel()

	const rid = "00000000-0000-4000-8000-000000000001"
	t.Run("heartbeat requires a correlation ID", func(t *testing.T) {
		t.Parallel()
		r, err := ParseRunReport("heartbeat", rid)
		require.NoError(t, err)
		assert.Equal(t, RunHeartbeat, r.Action)
		assert.True(t, r.Action.IsUpdate())
		_, err = ParseRunReport("heartbeat", "")
		assert.ErrorIs(t, err, ErrInvalidRun)
	})

	t.Run("progress requires a correlation ID", func(t *testing.T) {
		t.Parallel()
		r, err := ParseRunReport("progress", rid)
		require.NoError(t, err)
		r.ProgressMessage = "Archive uploaded"
		assert.Equal(t, RunProgress, r.Action)
		assert.NoError(t, r.Validate())
		_, err = ParseRunReport("progress", "")
		assert.ErrorIs(t, err, ErrInvalidRun)
	})

	t.Run("updates cannot complete an execution", func(t *testing.T) {
		t.Parallel()
		code := 0
		r := RunReport{ID: rid, Action: RunHeartbeat, ExitCode: &code}
		assert.ErrorIs(t, r.Validate(), ErrInvalidRun)
		assert.False(t, RunSuccess.IsUpdate())
	})

	t.Run("progress text belongs only to progress reports", func(t *testing.T) {
		t.Parallel()
		r := RunReport{ID: rid, Action: RunHeartbeat, ProgressMessage: "step"}
		assert.ErrorIs(t, r.Validate(), ErrInvalidFailureMessage)
		r.Action = RunProgress
		r.ProgressMessage = strings.Repeat("x", MaxFailureMessageBytes+1)
		assert.ErrorIs(t, r.Validate(), ErrFailureMessageTooLarge)
	})

	t.Run("stalls are terminal unmeasured executions", func(t *testing.T) {
		t.Parallel()
		assert.True(t, RunStalled.IsExpired())
		assert.True(t, RunTimedOut.IsExpired())
		assert.False(t, RunSucceeded.IsExpired())
		assert.Equal(t, "Stalled", RunStalled.Label())
	})
}

func TestRunReportExecutionSummary(t *testing.T) {
	t.Parallel()
	t.Run("successful completion accepts bounded summary", func(t *testing.T) {
		t.Parallel()
		report := RunReport{Action: RunSuccess, ExecutionSummary: strings.Repeat("x", MaxFailureMessageBytes)}
		require.NoError(t, report.Validate())
		report.ExecutionSummary += "x"
		assert.ErrorIs(t, report.Validate(), ErrFailureMessageTooLarge)
	})
	t.Run("summary cannot be attached to failure or start", func(t *testing.T) {
		t.Parallel()
		report := RunReport{Action: RunFailure, ExecutionSummary: "Not a failure diagnostic"}
		assert.ErrorIs(t, report.Validate(), ErrInvalidFailureMessage)
		report.Action = RunStart
		assert.ErrorIs(t, report.Validate(), ErrInvalidFailureMessage)
	})
}
