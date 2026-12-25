package ingestion

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/containeroo/echo/pkg/protocol"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMetricReport(t *testing.T) {
	t.Parallel()

	post := func(body string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/ping/backup/report", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json; charset=utf-8")
		return r
	}

	t.Run("ordinary Watchdog JSON bypasses report parsing", func(t *testing.T) {
		t.Parallel()
		repo := &recordingReporter{}
		response := httptest.NewRecorder()
		Ping(repo, slog.Default())(response, post(`{"status":"firing","alerts":[]}`))
		require.Equal(t, http.StatusOK, response.Code)
		assert.Equal(t, 1, repo.ordinary)
		assert.Empty(t, repo.reports)
	})
	t.Run("invalid report logs safe reason", func(t *testing.T) {
		t.Parallel()
		var output bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&output, nil))
		response := httptest.NewRecorder()
		MetricReport(&recordingReporter{}, logger)(response, post(`{"secret":"private-value"}`))
		require.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, output.String(), "invalid_report_metrics")
		assert.NotContains(t, output.String(), "private-value")
	})
	t.Run("JSON reports bypass ordinary batching", func(t *testing.T) {
		t.Parallel()

		repo := &recordingReporter{}

		response := httptest.NewRecorder()
		MetricReport(repo, slog.Default())(response, post(`{"metrics":{"files":0,"size":1.5}}`))
		require.Equal(t, 200, response.Code)
		require.Len(t, repo.reports, 1)
		assert.Equal(t, protocol.Metrics{"files": 0, "size": 1.5}, repo.reports[0].Metrics)
		assert.Zero(t, repo.ordinary)
	})

	t.Run("correlated JSON success preserves the run ID and observations", func(t *testing.T) {
		t.Parallel()

		repo := &recordingReporter{}
		response := httptest.NewRecorder()
		request := post(`{"metrics":{"files":4}}`)
		id := protocol.NewRunID()
		request.URL.RawQuery = "source=cron&rid=" + id

		MetricReport(repo, slog.Default())(response, request)

		require.Equal(t, http.StatusOK, response.Code)
		assert.Zero(t, repo.ordinary)
		assert.Equal(t, []protocol.RunReport{{
			Action: protocol.RunSuccess, ID: id, Metrics: protocol.Metrics{"files": 4},
		}}, repo.reports)
	})

	t.Run("numeric completion preserves diagnostic and exit code", func(t *testing.T) {
		t.Parallel()

		r, err := readMetricRequestForTest(post(`{"metrics":{"errors":3},"message":"disk full"}`), "7")
		require.NoError(t, err)

		assert.Equal(t, 7, *r.ExitCode)
		assert.Equal(t, "disk full", r.FailureMessage)
	})

	t.Run("rejects missing or malformed values", func(t *testing.T) {
		t.Parallel()

		_, err := readMetricRequestForTest(post(`{"metrics":{"errors":null}}`), "")
		require.ErrorIs(t, err, protocol.ErrInvalidMetrics)

		_, err = readMetricRequestForTest(post(`{"metrics":{}}`), "")
		require.ErrorIs(t, err, protocol.ErrInvalidMetrics)

		_, err = readMetricRequestForTest(post(`{"metrics":{"errors":2}}{}`), "")
		require.ErrorIs(t, err, protocol.ErrInvalidMetrics)

		_, err = readMetricRequestForTest(post(`{"metrics":{"errors":2}}`), "start")
		require.ErrorIs(t, err, protocol.ErrInvalidMetrics)

		_, err = readMetricRequestForTest(post(strings.Repeat("x", maxMetricBody+1)), "")
		require.ErrorIs(t, err, protocol.ErrMessageTooLarge)
	})
}

// readMetricRequestForTest exercises the same parsing stages as the metric endpoint.
func readMetricRequestForTest(r *http.Request, path string) (protocol.RunReport, error) {
	report, err := parseRunRequest(r, path)
	if err != nil {
		return report, err
	}
	return readMetricReport(r, report)
}
