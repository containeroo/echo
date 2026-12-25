package ingestion

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/protocol"
	"github.com/stretchr/testify/assert"
)

func TestReportRateLimit(t *testing.T) {
	t.Parallel()
	response := httptest.NewRecorder()
	writePingError(response, signal.ErrRateLimited)
	assert.Equal(t, http.StatusTooManyRequests, response.Code)
	assert.Equal(t, "1", response.Header().Get("Retry-After"))
}

func TestIngestionOverload(t *testing.T) {
	t.Parallel()
	response := httptest.NewRecorder()
	writePingError(response, ingestion.ErrUnavailable)
	assert.Equal(t, http.StatusServiceUnavailable, response.Code)
	assert.Equal(t, "1", response.Header().Get("Retry-After"))
}

// recordingReporter captures which storage path a public ping used.
type recordingReporter struct {
	// ordinary counts requests sent to the ingestion queue.
	ordinary int
	// reports contains the correlated execution reports.
	reports []protocol.RunReport
}

// Ping records an ordinary request.
func (r *recordingReporter) Ping(context.Context, string, string) error {
	r.ordinary++
	return nil
}

// ReportExecution records a correlated request.
func (r *recordingReporter) ReportExecution(_ context.Context, _, _ string, report protocol.RunReport) error {
	r.reports = append(r.reports, report)
	return nil
}

func TestPingQueryRouting(t *testing.T) {
	t.Parallel()
	const id = "00000000-0000-4000-8000-000000000001"

	send := func(query string, status int) *recordingReporter {
		t.Helper()
		repo := &recordingReporter{}
		response := httptest.NewRecorder()
		Ping(repo, slog.Default())(response, httptest.NewRequest(http.MethodPost, "/ping/backup?"+query, nil))
		assert.Equal(t, status, response.Code)
		return repo
	}

	t.Run("unrelated parameters preserve batching", func(t *testing.T) {
		repo := send("source=cron", http.StatusOK)
		assert.Equal(t, 1, repo.ordinary)
		assert.Empty(t, repo.reports)
	})
	t.Run("encoded key correlates success", func(t *testing.T) {
		repo := send("r%69d="+id, http.StatusOK)
		assert.Zero(t, repo.ordinary)
		assert.Equal(t, []protocol.RunReport{{ID: id, Action: protocol.RunSuccess}}, repo.reports)
	})
	t.Run("invalid queries never reach storage", func(t *testing.T) {
		for _, query := range []string{"rid=", "rid=" + id + "&rid=" + id, "source=%zz"} {
			repo := send(query, http.StatusBadRequest)
			assert.Zero(t, repo.ordinary)
			assert.Empty(t, repo.reports)
		}
	})
}
