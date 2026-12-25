package ingestion

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/protocol"
)

// failureMessageRetryAfter specifies the minimum retry delay in seconds.
const failureMessageRetryAfter = "1"

// runIDFromQuery rejects malformed queries and ambiguous correlation IDs.
func runIDFromQuery(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}

	query, err := url.ParseQuery(raw)
	if err != nil {
		return "", protocol.ErrInvalidRun
	}

	ids, ok := query[protocol.RunIDQuery]
	if !ok {
		return "", nil
	}

	if len(ids) != 1 || ids[0] == "" {
		return "", protocol.ErrInvalidRun
	}

	return ids[0], nil
}

// parseRunRequest converts the external path and correlation ID into a typed report.
func parseRunRequest(r *http.Request, path string) (protocol.RunReport, error) {
	runID, err := runIDFromQuery(r.URL.RawQuery)
	if err != nil {
		return protocol.RunReport{}, err
	}

	return protocol.ParseRunReport(path, runID)
}

// runReportFromRequest parses an execution action and its optional diagnostic.
func runReportFromRequest(r *http.Request, path string) (protocol.RunReport, error) {
	report, err := parseRunRequest(r, path)
	if err != nil {
		return protocol.RunReport{}, err
	}

	return readRunReport(r, report)
}

// readRunReport reads optional plain-text execution diagnostics.
func readRunReport(r *http.Request, report protocol.RunReport) (protocol.RunReport, error) {
	if r.Method != http.MethodPost {
		return report, nil
	}

	var err error

	switch {
	case report.Action == protocol.RunFailure:
		report.FailureMessage, err = readReportText(r)
	case report.Action == protocol.RunProgress:
		report.ProgressMessage, err = readReportText(r)
	case report.Action == protocol.RunSuccess && report.ExitCode != nil:
		// Only explicit success reports carry a summary. Ordinary pings ignore their body.
		report.ExecutionSummary, err = readReportText(r)
	}

	return report, err
}

// readReportText reads bounded report text without silently truncating oversized bodies.
func readReportText(r *http.Request) (string, error) {
	if r.ContentLength > protocol.MaxMessageBytes {
		return "", protocol.ErrMessageTooLarge
	}

	if r.Body == nil || r.Body == http.NoBody {
		return "", nil
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, protocol.MaxMessageBytes+1))
	if err != nil {
		return "", protocol.ErrInvalidMessage
	}

	message := string(body)
	if err := protocol.ValidateMessage(message); err != nil {
		return "", err
	}

	// Normalize line endings so a diagnostic displays consistently in HTML and notification bodies.
	message = strings.ReplaceAll(message, "\r\n", "\n")
	message = strings.ReplaceAll(message, "\r", "\n")

	return strings.TrimSpace(message), nil
}

// writePingError returns fixed public diagnostics without exposing caller-supplied text or storage errors.
func writePingError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, signal.ErrRateLimited):
		w.Header().Set("Retry-After", failureMessageRetryAfter)
		http.Error(w, "Report rate limit exceeded", http.StatusTooManyRequests)
	case errors.Is(err, ingestion.ErrUnavailable):
		w.Header().Set("Retry-After", failureMessageRetryAfter)
		http.Error(w, "Ping unavailable", http.StatusServiceUnavailable)
	case errors.Is(err, signal.ErrUnauthorized):
		w.Header().Set("WWW-Authenticate", `Bearer realm="Echo"`)
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
	case errors.Is(err, signal.ErrUnknown):
		http.Error(w, "Not found", http.StatusNotFound)
	case errors.Is(err, protocol.ErrInvalidMetrics):
		http.Error(w, "Invalid report metrics", http.StatusBadRequest)
	case errors.Is(err, protocol.ErrInvalidRun):
		http.Error(w, "Invalid run ID or exit code", http.StatusBadRequest)
	case errors.Is(err, protocol.ErrMessageTooLarge):
		http.Error(w, "Report message too large", http.StatusRequestEntityTooLarge)
	case errors.Is(err, protocol.ErrInvalidMessage):
		http.Error(w, "Invalid report message", http.StatusBadRequest)
	default:
		http.Error(w, "Ping unavailable", http.StatusServiceUnavailable)
	}
}
