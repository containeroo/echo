package client

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/pkg/protocol"
)

func TestReportingContract(t *testing.T) {
	t.Parallel()

	id := protocol.NewRunID()
	reports := make(chan protocol.RunReport, 6)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		action := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/echo/ping/backup"), "/")
		report, err := protocol.ParseRunReport(action, r.URL.Query().Get(protocol.RunIDQuery))
		if !assert.NoError(t, err) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		switch report.Action {
		case protocol.RunFailure:
			report.FailureMessage = string(body)
		case protocol.RunProgress:
			report.ProgressMessage = string(body)
		case protocol.RunSuccess:
			if report.ExitCode != nil {
				report.ExecutionSummary = string(body)
			}
		}
		if !assert.NoError(t, report.Validate()) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		reports <- report
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	api, err := New(server.URL+"/echo/ping/backup", "")
	require.NoError(t, err)

	require.NoError(t, api.Ping(t.Context()))
	require.NoError(t, api.Start(t.Context(), id))
	require.NoError(t, api.Heartbeat(t.Context(), id))
	require.NoError(t, api.Progress(t.Context(), id, "working"))
	require.NoError(t, api.Complete(t.Context(), id, 0, "done"))
	require.NoError(t, api.Fail(t.Context(), id, "failed"))

	assert.Equal(t, protocol.RunReport{Action: protocol.RunSuccess}, <-reports)
	assert.Equal(t, protocol.RunReport{ID: id, Action: protocol.RunStart}, <-reports)
	assert.Equal(t, protocol.RunReport{ID: id, Action: protocol.RunHeartbeat}, <-reports)
	assert.Equal(t, protocol.RunReport{ID: id, Action: protocol.RunProgress, ProgressMessage: "working"}, <-reports)
	zero := 0
	assert.Equal(t, protocol.RunReport{ID: id, Action: protocol.RunSuccess, ExitCode: &zero, ExecutionSummary: "done"}, <-reports)
	assert.Equal(t, protocol.RunReport{ID: id, Action: protocol.RunFailure, FailureMessage: "failed"}, <-reports)
}
