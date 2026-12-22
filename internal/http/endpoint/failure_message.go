package endpoint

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

// runReportFromRequest validates correlation and reads bounded text for failure, progress and explicit success POST reports.
func runReportFromRequest(r *http.Request, action string) (protocol.RunReport, error) {
	var query url.Values
	var err error
	if r.URL.RawQuery != "" {
		query, err = url.ParseQuery(r.URL.RawQuery)
	}
	if err != nil {
		return protocol.RunReport{}, protocol.ErrInvalidRun
	}
	values := query[protocol.RunIDQuery]
	if len(values) > 1 || (len(values) == 1 && values[0] == "") {
		return protocol.RunReport{}, protocol.ErrInvalidRun
	}
	report, err := protocol.ParseRunReport(action, query.Get(protocol.RunIDQuery))
	if err != nil {
		return protocol.RunReport{}, err
	}
	if r.Method != http.MethodPost {
		return report, nil
	}

	switch {
	case report.Action == protocol.RunFailure:
		report.FailureMessage, err = readReportText(r)
	case report.Action == protocol.RunProgress:
		report.ProgressMessage, err = readReportText(r)
	case action == "0":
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
		w.Header().Set("Retry-After", "1")
		http.Error(w, "Report rate limit exceeded", http.StatusTooManyRequests)
	case errors.Is(err, ingestion.ErrUnavailable):
		w.Header().Set("Retry-After", "1")
		http.Error(w, "Ping unavailable", http.StatusServiceUnavailable)
	case errors.Is(err, signal.ErrUnauthorized):
		w.Header().Set("WWW-Authenticate", `Bearer realm="Echo"`)
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
	case errors.Is(err, signal.ErrUnknown):
		http.Error(w, "Not found", http.StatusNotFound)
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
