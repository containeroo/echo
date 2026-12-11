package endpoint

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunReportFailureMessage(t *testing.T) {
	t.Parallel()

	t.Run("plain text and normalized line endings", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest(http.MethodPost, "/ping/backup/fail", strings.NewReader(" Disk full\r\nRetry later\n"))
		report, err := runReportFromRequest(r, "fail")
		require.NoError(t, err)
		assert.Equal(t, signal.RunFailure, report.Action)
		assert.Equal(t, "Disk full\nRetry later", report.FailureMessage)
	})

	t.Run("numeric exit code and correlation ID", func(t *testing.T) {
		t.Parallel()

		const rid = "00000000-0000-4000-8000-000000000001"
		r := httptest.NewRequest(http.MethodPost, "/ping/backup/7?rid="+rid, strings.NewReader("Destination unavailable"))
		report, err := runReportFromRequest(r, "7")
		require.NoError(t, err)
		assert.Equal(t, rid, report.ID)
		require.NotNil(t, report.ExitCode)
		assert.Equal(t, 7, *report.ExitCode)
		assert.Equal(t, "Destination unavailable", report.FailureMessage)
	})

	t.Run("chunked oversized body", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest(http.MethodPost, "/ping/backup/fail", strings.NewReader(strings.Repeat("x", signal.MaxFailureMessageBytes+1)))
		r.ContentLength = -1
		_, err := runReportFromRequest(r, "fail")
		assert.ErrorIs(t, err, signal.ErrFailureMessageTooLarge)
	})

	t.Run("success summary is separate from failure diagnostic and GET ignores body", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest(http.MethodPost, "/ping/backup/0", strings.NewReader("ignored"))
		report, err := runReportFromRequest(r, "0")
		require.NoError(t, err)
		assert.Empty(t, report.FailureMessage)
		assert.Equal(t, "ignored", report.ExecutionSummary)
		r = httptest.NewRequest(http.MethodGet, "/ping/backup/fail", strings.NewReader("ignored"))
		report, err = runReportFromRequest(r, "fail")
		require.NoError(t, err)
		assert.Empty(t, report.FailureMessage)
	})

	t.Run("empty legacy failure", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest(http.MethodPost, "/ping/backup/fail", nil)
		report, err := runReportFromRequest(r, "fail")
		require.NoError(t, err)
		assert.Empty(t, report.FailureMessage)
	})

	t.Run("rejects repeated correlation IDs", func(t *testing.T) {
		t.Parallel()

		const rid = "00000000-0000-4000-8000-000000000001"
		r := httptest.NewRequest(http.MethodPost, "/ping/backup/fail?rid="+rid+"&rid="+rid, nil)
		_, err := runReportFromRequest(r, "fail")
		assert.ErrorIs(t, err, signal.ErrInvalidRun)
	})

	t.Run("rejects an explicitly empty correlation ID", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest(http.MethodPost, "/ping/backup/fail?rid=", nil)
		_, err := runReportFromRequest(r, "fail")
		assert.ErrorIs(t, err, signal.ErrInvalidRun)
	})
}

func TestReadFailureMessage(t *testing.T) {
	t.Parallel()

	t.Run("accepts a body exactly at the byte limit", func(t *testing.T) {
		t.Parallel()

		message := strings.Repeat("x", signal.MaxFailureMessageBytes)
		r := httptest.NewRequest(http.MethodPost, "/ping/backup/fail", strings.NewReader(message))
		got, err := readFailureMessage(r)
		require.NoError(t, err)
		assert.Equal(t, message, got)
	})

	t.Run("normalizes standalone carriage returns", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest(http.MethodPost, "/ping/backup/fail", strings.NewReader("first\rsecond"))
		got, err := readFailureMessage(r)
		require.NoError(t, err)
		assert.Equal(t, "first\nsecond", got)
	})

	t.Run("rejects malformed UTF-8", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest(http.MethodPost, "/ping/backup/fail", strings.NewReader("\xff"))
		_, err := readFailureMessage(r)
		assert.ErrorIs(t, err, signal.ErrInvalidFailureMessage)
	})
}

func TestRunReportProgressMessage(t *testing.T) {
	t.Parallel()

	const path = "/ping/backup/progress?rid=00000000-0000-4000-8000-000000000001"
	t.Run("POST retains normalized progress text", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(" Uploading archive\r\nPlease wait "))
		report, err := runReportFromRequest(r, "progress")
		require.NoError(t, err)
		assert.Equal(t, signal.RunProgress, report.Action)
		assert.Equal(t, "Uploading archive\nPlease wait", report.ProgressMessage)
		assert.Empty(t, report.FailureMessage)
	})

	t.Run("GET does not retain text", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest(http.MethodGet, path, strings.NewReader("ignored"))
		report, err := runReportFromRequest(r, "progress")
		require.NoError(t, err)
		assert.Empty(t, report.ProgressMessage)
	})

	t.Run("oversized body rejected", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(strings.Repeat("x", signal.MaxFailureMessageBytes+1)))
		_, err := runReportFromRequest(r, "progress")
		assert.ErrorIs(t, err, signal.ErrFailureMessageTooLarge)
	})

	t.Run("heartbeat ignores body", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader("ignored"))
		report, err := runReportFromRequest(r, "heartbeat")
		require.NoError(t, err)
		assert.Empty(t, report.ProgressMessage)
	})
}

func TestRunReportExecutionSummary(t *testing.T) {
	t.Parallel()

	t.Run("explicit success normalizes plain text", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest(http.MethodPost, "/ping/backup/0", strings.NewReader(" Backup complete\r\nChecksums verified "))
		report, err := runReportFromRequest(r, "0")
		require.NoError(t, err)
		assert.Equal(t, signal.RunSuccess, report.Action)
		assert.Equal(t, "Backup complete\nChecksums verified", report.ExecutionSummary)
		assert.Empty(t, report.FailureMessage)
	})
	t.Run("ordinary ping body remains ignored", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest(http.MethodPost, "/ping/backup", strings.NewReader(strings.Repeat("x", signal.MaxFailureMessageBytes+1)))
		report, err := runReportFromRequest(r, "")
		require.NoError(t, err)
		assert.Empty(t, report.ExecutionSummary)
	})
	t.Run("GET ignores summary", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest(http.MethodGet, "/ping/backup/0", strings.NewReader("ignored"))
		report, err := runReportFromRequest(r, "0")
		require.NoError(t, err)
		assert.Empty(t, report.ExecutionSummary)
	})
	t.Run("oversized success is rejected", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest(http.MethodPost, "/ping/backup/0", strings.NewReader(strings.Repeat("x", signal.MaxFailureMessageBytes+1)))
		r.ContentLength = -1
		_, err := runReportFromRequest(r, "0")
		assert.ErrorIs(t, err, signal.ErrFailureMessageTooLarge)
	})
	t.Run("invalid UTF-8 is rejected", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest(http.MethodPost, "/ping/backup/0", strings.NewReader("\xff"))
		_, err := runReportFromRequest(r, "0")
		assert.ErrorIs(t, err, signal.ErrInvalidFailureMessage)
	})
}
