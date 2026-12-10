package signal

import (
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
