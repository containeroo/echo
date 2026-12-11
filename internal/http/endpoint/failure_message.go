package endpoint

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/containeroo/echo/internal/signal"
)

// runReportFromRequest validates correlation and reads bounded text for failure, progress and explicit success POST reports.
func runReportFromRequest(r *http.Request, action string) (signal.RunReport, error) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return signal.RunReport{}, signal.ErrInvalidRun
	}
	values := query["rid"]
	if len(values) > 1 || (len(values) == 1 && values[0] == "") {
		return signal.RunReport{}, signal.ErrInvalidRun
	}
	report, err := signal.ParseRunReport(action, query.Get("rid"))
	if err != nil {
		return signal.RunReport{}, err
	}
	if report.Action == signal.RunFailure && r.Method == http.MethodPost {
		report.FailureMessage, err = readFailureMessage(r)
	}
	if report.Action == signal.RunProgress && r.Method == http.MethodPost {
		report.ProgressMessage, err = readFailureMessage(r)
	}
	if action == "0" && r.Method == http.MethodPost {
		report.ExecutionSummary, err = readFailureMessage(r)
	}
	return report, err
}

// readFailureMessage reads bounded report text without silently truncating oversized bodies.
func readFailureMessage(r *http.Request) (string, error) {
	if r.ContentLength > signal.MaxFailureMessageBytes {
		return "", signal.ErrFailureMessageTooLarge
	}
	if r.Body == nil || r.Body == http.NoBody {
		return "", nil
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, signal.MaxFailureMessageBytes+1))
	if err != nil {
		return "", signal.ErrInvalidFailureMessage
	}
	message := string(body)
	if err := signal.ValidateFailureMessage(message); err != nil {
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
	case errors.Is(err, signal.ErrUnauthorized):
		w.Header().Set("WWW-Authenticate", `Bearer realm="Echo"`)
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
	case errors.Is(err, signal.ErrUnknown):
		http.Error(w, "Not found", http.StatusNotFound)
	case errors.Is(err, signal.ErrInvalidRun):
		http.Error(w, "Invalid run ID or exit code", http.StatusBadRequest)
	case errors.Is(err, signal.ErrFailureMessageTooLarge):
		http.Error(w, "Report message too large", http.StatusRequestEntityTooLarge)
	case errors.Is(err, signal.ErrInvalidFailureMessage):
		http.Error(w, "Invalid report message", http.StatusBadRequest)
	default:
		http.Error(w, "Ping unavailable", http.StatusServiceUnavailable)
	}
}
