package endpoint

import (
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
		r := httptest.NewRequest(http.MethodPost, "/ping/backup", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json; charset=utf-8")
		return r
	}

	t.Run("JSON reports bypass ordinary batching", func(t *testing.T) {
		t.Parallel()

		repo := &recordingReporter{}

		response := httptest.NewRecorder()
		Ping(repo)(response, post(`{"metrics":{"files":0,"size":1.5}}`))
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

		Ping(repo)(response, request)

		require.Equal(t, http.StatusOK, response.Code)
		assert.Zero(t, repo.ordinary)
		assert.Equal(t, []protocol.RunReport{{
			Action: protocol.RunSuccess, ID: id, Metrics: protocol.Metrics{"files": 4},
		}}, repo.reports)
	})

	t.Run("numeric completion preserves diagnostic and exit code", func(t *testing.T) {
		t.Parallel()

		r, err := runReportFromRequest(post(`{"metrics":{"errors":3},"message":"disk full"}`), "7")
		require.NoError(t, err)

		assert.Equal(t, 7, *r.ExitCode)
		assert.Equal(t, "disk full", r.FailureMessage)
	})

	t.Run("rejects missing or malformed values", func(t *testing.T) {
		t.Parallel()

		_, err := runReportFromRequest(post(`{"metrics":{"errors":null}}`), "")
		require.ErrorIs(t, err, protocol.ErrInvalidMetrics)

		_, err = runReportFromRequest(post(`{"metrics":{}}`), "")
		require.ErrorIs(t, err, protocol.ErrInvalidMetrics)

		_, err = runReportFromRequest(post(`{"metrics":{"errors":2}}{}`), "")
		require.ErrorIs(t, err, protocol.ErrInvalidMetrics)

		_, err = runReportFromRequest(post(`{"metrics":{"errors":2}}`), "start")
		require.ErrorIs(t, err, protocol.ErrInvalidMetrics)

		_, err = runReportFromRequest(post(strings.Repeat("x", maxMetricBody+1)), "")
		require.ErrorIs(t, err, protocol.ErrMessageTooLarge)
	})
}
