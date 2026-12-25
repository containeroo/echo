package ingestion

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/protocol"
)

// pingReporter supplies ordinary and explicitly correlated report operations.
type pingReporter interface {
	// Ping records an ordinary successful report.
	Ping(context.Context, string, string) error
	signal.ExecutionReporter
}

// Ping queues ordinary successes and records correlated or metric reports individually.
func Ping(repo pingReporter, logger *slog.Logger) http.HandlerFunc {
	return pingHandler(func(r *http.Request, id, token string) error {
		if r.URL.RawQuery == "" {
			return repo.Ping(r.Context(), id, token)
		}

		runID, err := runIDFromQuery(r.URL.RawQuery)
		if err != nil {
			return err
		}

		if runID == "" {
			return repo.Ping(r.Context(), id, token)
		}

		report, err := protocol.ParseRunReport("", runID)
		if err != nil {
			return err
		}

		return repo.ReportExecution(r.Context(), id, token, report)
	}, logger)
}

// ExecutionPing records an execution action selected by the request path.
func ExecutionPing(repo signal.ExecutionReporter, logger *slog.Logger) http.HandlerFunc {
	return pingHandler(func(r *http.Request, id, token string) error {
		report, err := runReportFromRequest(r, r.PathValue("action"))
		if err != nil {
			return err
		}

		return repo.ReportExecution(r.Context(), id, token, report)
	}, logger)
}

// MetricReport accepts structured terminal reports on the dedicated reporting path.
func MetricReport(repo signal.ExecutionReporter, logger *slog.Logger) http.HandlerFunc {
	return pingHandler(func(r *http.Request, id, token string) error {
		report, err := parseRunRequest(r, r.PathValue("action"))
		if err != nil {
			return err
		}

		report, err = readMetricReport(r, report)
		if err != nil {
			return err
		}

		return repo.ReportExecution(r.Context(), id, token, report)
	}, logger)
}

// logPingError records fixed diagnostics without logging identifiers, tokens or request bodies.
func logPingError(logger *slog.Logger, r *http.Request, err error) {
	reason := "ping_unavailable"
	level := slog.LevelWarn

	switch {
	case errors.Is(err, protocol.ErrInvalidMetrics):
		reason = "invalid_report_metrics"
	case errors.Is(err, protocol.ErrInvalidRun):
		reason = "invalid_run"
	case errors.Is(err, protocol.ErrInvalidMessage):
		reason = "invalid_report_message"
	case errors.Is(err, protocol.ErrMessageTooLarge):
		reason = "report_message_too_large"
	case errors.Is(err, signal.ErrRateLimited):
		reason = "report_rate_limited"
	case errors.Is(err, signal.ErrUnauthorized):
		reason = "unauthorized"
		level = slog.LevelDebug
	case errors.Is(err, signal.ErrUnknown):
		reason = "unknown_signal"
		level = slog.LevelDebug
	case errors.Is(err, ingestion.ErrUnavailable):
		reason = "ingestion_unavailable"
	default:
		level = slog.LevelError
	}

	logger.Log(r.Context(), level, "ping rejected",
		"component", "ingestion",
		"event", "ping_rejected",
		"reason", reason,
		"method", r.Method,
		"content_type", r.Header.Get("Content-Type"),
	)
}

// pingHandler handles the common public signal reporting protocol.
func pingHandler(report func(*http.Request, string, string) error, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		headers := w.Header()
		// The application security policy normally sets no-store already.
		// Keep the same guarantee when the endpoint is used independently.
		if !hasNoStoreCacheControl(headers) {
			headers.Set("Cache-Control", "no-store")
		}
		headers.Set("Content-Type", "text/plain; charset=utf-8")

		var token string
		if authorization := r.Header["Authorization"]; len(authorization) != 0 {
			token = security.Bearer(authorization)
		}

		if err := report(r, r.PathValue("id"), token); err != nil {
			logPingError(logger, r, err)
			writePingError(w, err)
			return
		}

		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(pingOKResponse)
	}
}

// pingOKResponse is the immutable successful ping response.
var pingOKResponse = []byte("OK\n")

// hasNoStoreCacheControl reports whether Cache-Control contains exactly one no-store value.
func hasNoStoreCacheControl(headers http.Header) bool {
	values := headers.Values("Cache-Control")
	return len(values) == 1 && values[0] == "no-store"
}
