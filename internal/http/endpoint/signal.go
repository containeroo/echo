package endpoint

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/protocol"
)

// maxSignalFormBodySize accommodates URL-encoded descriptions and 32 Unicode labels.
const maxSignalFormBodySize = 256 * 1024

// Dashboard renders configured signals and their current states.
func Dashboard(repo signal.SignalQueries, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		renderSignalDashboard(w, r, repo, p, nil)
	}
}

// renderSignalDashboard renders the list with an optional configuration modal.
func renderSignalDashboard(w http.ResponseWriter, r *http.Request, repo signal.SignalQueries, p *Pages, editor *signalFormData) {
	data := dashboardData{
		Title:        "Signals",
		Page:         "dashboard",
		User:         currentUser(r).Name,
		SignalEditor: editor,
	}

	var err error
	if data.Signals, err = repo.Signals(r.Context()); err != nil {
		p.failure(r, w, err, "Unable to load signals.")
		return
	}

	p.render(r, w, http.StatusOK, &data)
}

// finishSaveError writes a form error and reports whether saving succeeded.
func finishSaveError(p *Pages, w http.ResponseWriter, r *http.Request, err error) bool {
	if err == nil {
		return true
	}

	switch {
	case errors.Is(err, signal.ErrInvalid):
		writeInvalidSaveError(p, w, r, err)
	case errors.Is(err, group.ErrQuota):
		p.formProblem(r, w, http.StatusConflict, "The group has reached its resource quota.", nil)
	case errors.Is(err, group.ErrManaged):
		p.formProblem(r, w, http.StatusForbidden, "Resource is managed by configuration.", nil)
	case errors.Is(err, group.ErrForbidden):
		p.formProblem(r, w, http.StatusForbidden, "Access denied.", nil)
	case errors.Is(err, signal.ErrUnknown):
		p.formProblem(r, w, http.StatusNotFound, "Resource not found.", nil)
	default:
		p.failure(r, w, err, "Unable to save changes.")
	}

	return false
}

// writeInvalidSaveError preserves field-specific validation feedback when available.
func writeInvalidSaveError(p *Pages, w http.ResponseWriter, r *http.Request, err error) {
	if field, ok := errors.AsType[*signal.FieldError](err); ok {
		p.formProblem(r, w, http.StatusBadRequest, field.Message, map[string]string{field.Field: field.Message})
		return
	}

	p.formProblem(r, w, http.StatusBadRequest, err.Error(), nil)
}

// signalSaveRepository persists signals and resolves the saved browser destination.
type signalSaveRepository interface {
	signal.SignalMutations
	// Signal resolves the saved signal and its canonical browser slug.
	Signal(context.Context, string) (signal.Record, error)
}

// SaveSignal parses and persists an interval-based or cron-based signal.
func SaveSignal(repo signalSaveRepository, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := parseForm(w, r, maxSignalFormBodySize); err != nil {
			p.formProblem(r, w, http.StatusBadRequest, "Unable to read the submitted form.", nil)
			return
		}

		id := strings.TrimSpace(r.PostForm.Get("id"))

		record, token, err := signalFromForm(id, r.PostForm)
		if !finishSaveError(p, w, r, err) {
			return
		}

		saved, err := repo.SaveSignal(r.Context(), record)
		if !finishSaveError(p, w, r, err) {
			return
		}

		destination := savedSignalDestination(r, repo, saved)
		if token != "" {
			p.showPingToken(w, r, token, destination)
			return
		}

		p.redirect(w, r, destination)
	}
}

// signalFromForm parses the schedule, credentials and metadata without persisting the signal.
func signalFromForm(id string, form url.Values) (signal.Record, string, error) {
	schedule, err := scheduleFromForm(form)
	if err != nil {
		return signal.Record{}, "", err
	}

	limits, err := executionLimits(
		form.Get("max_runtime"),
		form.Get("runtime_warning"),
		form.Get("heartbeat_timeout"),
		form.Get("progress_timeout"),
	)
	if err != nil {
		return signal.Record{}, "", err
	}

	degradation, err := degradationFromForm(form)
	if err != nil {
		return signal.Record{}, "", err
	}

	secure := form.Get("secure") == "on"

	token, err := pingTokenFromForm(form, secure)
	if err != nil {
		return signal.Record{}, "", err
	}

	var digest []byte
	if token != "" {
		digest = security.Digest(token)
	}

	autoAlias := automaticPingAlias(id, form)
	var alias string
	if !autoAlias {
		alias, err = pingAliasFromForm(form)
	}
	if err != nil {
		return signal.Record{}, "", err
	}

	labels, err := labelsFromForm(form)
	if err != nil {
		return signal.Record{}, "", err
	}

	metrics, err := metricsFromForm(form)
	if err != nil {
		return signal.Record{}, "", err
	}

	return signal.Record{
		ID:                id,
		PingAlias:         alias,
		AutoPingAlias:     autoAlias,
		Title:             form.Get("title"),
		Description:       form.Get("description"),
		Labels:            labels,
		Schedule:          schedule,
		MaxRuntime:        limits.MaxRuntime,
		RuntimeWarning:    limits.RuntimeWarning,
		Metrics:           metrics,
		Degradation:       degradation,
		HeartbeatTimeout:  limits.HeartbeatTimeout,
		ProgressTimeout:   limits.ProgressTimeout,
		FailureMessages:   form.Get("failure_messages") == "on",
		SuccessSummaries:  form.Get("success_summaries") == "on",
		StartImmediately:  form.Get("start") == "now",
		Receivers:         form["receiver"],
		DisabledReceivers: mutedFromForm(form),
		Secure:            secure,
		PingTokenHash:     digest,
	}, token, nil
}

// mutedFromForm ignores mute controls for receivers that are no longer assigned.
func mutedFromForm(form url.Values) []string {
	var muted []string
	for _, id := range form["disabled_receiver"] {
		if slices.Contains(form["receiver"], id) {
			muted = append(muted, id)
		}
	}
	return muted
}

// automaticPingAlias distinguishes untouched suggestions from manually edited aliases.
func automaticPingAlias(id string, form url.Values) bool {
	if id != "" || form.Get("custom_ping") != "on" {
		return false
	}
	if form.Get("ping_alias_auto") == "on" {
		return true
	}
	// Without JavaScript, an empty untouched field still requests a generated alias.
	return form.Get("ping_alias_auto") == "fallback" && strings.TrimSpace(form.Get("ping_alias")) == ""
}

// pingAliasFromForm parses a custom ping name only when enabled.
func pingAliasFromForm(form url.Values) (string, error) {
	if form.Get("custom_ping") != "on" {
		return "", nil
	}

	alias := strings.TrimSpace(form.Get("ping_alias"))
	if alias == "" {
		return "", signal.InvalidField("ping_alias", "Enter a custom ping name.")
	}

	return alias, nil
}

// labelsFromForm collects complete, unique label rows without silently replacing keys.
func labelsFromForm(form url.Values) (signal.Labels, error) {
	keys, values := form["label_key"], form["label_value"]
	if len(keys) != len(values) {
		return nil, signal.InvalidField("label_key", "Incomplete label row.")
	}

	labels := make(signal.Labels, len(keys))
	for i, key := range keys {
		key = strings.TrimSpace(key)
		if key == "" && values[i] == "" {
			continue
		}

		if key == "" {
			return nil, signal.InvalidField("label_key", "Enter a label key.")
		}

		if _, exists := labels[key]; exists {
			return nil, signal.InvalidField("label_key", "Label keys must be unique.")
		}
		labels[key] = values[i]
	}

	return labels, nil
}

// scheduleFromForm parses interval or cron inputs into a signal schedule.
func scheduleFromForm(form url.Values) (signal.Schedule, error) {
	var schedule signal.Schedule

	switch form.Get("schedule") {
	case "cron":
		schedule.Cron = strings.TrimSpace(form.Get("cron"))
		schedule.Timezone = strings.TrimSpace(form.Get("timezone"))
		if schedule.Cron == "" {
			return schedule, signal.InvalidField("cron", "Enter a cron expression.")
		}
	case "", "interval":
		every, err := time.ParseDuration(form.Get("every"))
		if err != nil {
			return schedule, signal.InvalidField("every", "Enter an interval such as 5m or 1h.")
		}
		schedule.ExpectedEvery = every
	default:
		return schedule, signal.InvalidField("schedule", "Select Interval or Cron.")
	}

	graceInput := strings.TrimSpace(form.Get("grace-period"))
	if graceInput == "" {
		return schedule, nil
	}

	grace, err := time.ParseDuration(graceInput)
	if err != nil {
		return schedule, signal.InvalidField("grace-period", "Enter a grace period such as 0s or 30s.")
	}
	schedule.GracePeriod = grace

	return schedule, nil
}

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
