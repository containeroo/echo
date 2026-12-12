package metrics

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewRegistry(t *testing.T) {
	t.Parallel()

	t.Run("disabled registry allocates no collectors", func(t *testing.T) {
		t.Parallel()

		r := NewRegistry(false, "test", nil)

		assert.Nil(t, r.registry)
		assert.Nil(t, r.httpRequests)
		assert.Nil(t, r.deliveryOutcomes)
		assert.Nil(t, r.leaseRecoveries)

		r.RecordReport(signal.ReportPing)
		w := httptest.NewRecorder()
		r.Metrics().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("isolated registries expose build and runtime metrics", func(t *testing.T) {
		t.Parallel()

		first := NewRegistry(true, "v1.2.3", nil)
		second := NewRegistry(true, "v2.0.0", nil)
		first.RecordReport(signal.ReportPing)

		assert.Contains(t, scrape(t, first), `echo_build_info{version="v1.2.3"} 1`)

		output := scrape(t, second)
		assert.Contains(t, output, `echo_build_info{version="v2.0.0"} 1`)
		assert.Contains(t, output, `echo_signal_reports_total{kind="ping"} 0`)
		assert.Contains(t, output, "go_goroutines")
	})
}

func TestRecordReport(t *testing.T) {
	t.Parallel()

	t.Run("counts accepted pings and explicit failures separately", func(t *testing.T) {
		t.Parallel()

		r := NewRegistry(true, "test", nil)
		r.RecordReport(signal.ReportPing)
		r.RecordReport(signal.ReportPing)
		r.RecordReport(signal.ReportFailure)
		output := scrape(t, r)
		assert.Contains(t, output, `echo_signal_reports_total{kind="ping"} 2`)
		assert.Contains(t, output, `echo_signal_reports_total{kind="fail"} 1`)
	})
}

// scrape retrieves the exposition of one private registry.
func scrape(t *testing.T, registry *Registry) string {
	t.Helper()

	w := httptest.NewRecorder()
	registry.Metrics().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))

	require.Equal(t, http.StatusOK, w.Code)
	return w.Body.String()
}

func TestNilRegistry(t *testing.T) {
	t.Parallel()

	t.Run("nil registry disables all instrumentation", func(t *testing.T) {
		t.Parallel()

		var registry *Registry
		registry.RecordReport(signal.ReportPing)
		registry.RecordReport(signal.ReportFailure)
		w := httptest.NewRecorder()
		registry.Metrics().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))

		assert.Equal(t, http.StatusNotFound, w.Code)

		w = httptest.NewRecorder()
		registry.InstrumentHTTP(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))

		assert.Equal(t, http.StatusNoContent, w.Code)

		queue := &leadershipFixture{}
		assert.Same(t, queue, registry.InstrumentScheduler(queue))

		failure := errors.New("send failure")
		send := registry.InstrumentSender(func(context.Context, signal.Receiver, signal.Event) error {
			return failure
		})
		require.ErrorIs(t, send(t.Context(), signal.Receiver{}, signal.Event{}), failure)

		test := registry.InstrumentTestSender(func(context.Context, signal.Receiver, signal.EventKind) error {
			return failure
		})
		testErr := test(t.Context(), signal.Receiver{}, signal.EventMissing)
		require.ErrorIs(t, testErr, failure)
	})

	t.Run("invalid report does not create an unbounded metric label", func(t *testing.T) {
		t.Parallel()

		registry := NewRegistry(true, "test", nil)
		registry.RecordReport(signal.ReportKind("private-id"))

		assert.NotContains(t, scrape(t, registry), "private-id")
	})
}

func TestPreboundReportKinds(t *testing.T) {
	t.Parallel()

	r := NewRegistry(true, "test", nil)
	r.RecordReport(signal.ReportStart)
	r.RecordReport(signal.ReportHeartbeat)
	r.RecordReport(signal.ReportProgress)
	r.RecordReport(signal.ReportPing)
	r.RecordReport(signal.ReportFailure)
	r.RecordReport(signal.ReportKind("invalid"))

	output := scrape(t, r)
	assert.Contains(t, output, `echo_signal_reports_total{kind="start"} 1`)
	assert.Contains(t, output, `echo_signal_reports_total{kind="heartbeat"} 1`)
	assert.Contains(t, output, `echo_signal_reports_total{kind="progress"} 1`)
	assert.Contains(t, output, `echo_signal_reports_total{kind="ping"} 1`)
	assert.Contains(t, output, `echo_signal_reports_total{kind="fail"} 1`)
	assert.NotContains(t, output, `kind="invalid"`)
}
