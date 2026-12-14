package protocol

import (
	"strings"
	"testing"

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

func TestRunReportValidate(t *testing.T) {
	t.Parallel()

	t.Run("failure only", func(t *testing.T) {
		t.Parallel()

		assert.NoError(t, (RunReport{Action: RunFailure, FailureMessage: "Disk full"}).Validate())
		assert.ErrorIs(t, (RunReport{Action: RunStart, FailureMessage: "Disk full"}).Validate(), ErrInvalidMessage)
		assert.ErrorIs(t, (RunReport{Action: RunSuccess, FailureMessage: "Disk full"}).Validate(), ErrInvalidMessage)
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
		assert.ErrorIs(t, r.Validate(), ErrInvalidMessage)
		r.Action = RunProgress
		r.ProgressMessage = strings.Repeat("x", MaxMessageBytes+1)
		assert.ErrorIs(t, r.Validate(), ErrMessageTooLarge)
	})
}

func TestRunReportExecutionSummary(t *testing.T) {
	t.Parallel()
	t.Run("successful completion accepts bounded summary", func(t *testing.T) {
		t.Parallel()
		report := RunReport{Action: RunSuccess, ExecutionSummary: strings.Repeat("x", MaxMessageBytes)}
		require.NoError(t, report.Validate())
		report.ExecutionSummary += "x"
		assert.ErrorIs(t, report.Validate(), ErrMessageTooLarge)
	})
	t.Run("summary cannot be attached to failure or start", func(t *testing.T) {
		t.Parallel()
		report := RunReport{Action: RunFailure, ExecutionSummary: "Not a failure diagnostic"}
		assert.ErrorIs(t, report.Validate(), ErrInvalidMessage)
		report.Action = RunStart
		assert.ErrorIs(t, report.Validate(), ErrInvalidMessage)
	})
}
