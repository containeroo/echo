package endpoint

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/http/response"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
)

// cronPreviewOccurrences sets the number of upcoming schedule occurrences shown.
const cronPreviewOccurrences = 3

// Dashboard renders configured signals and their current states.
func Dashboard(repo signal.SignalQueries, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data := dashboardData{
			Title: "Signals",
			Page:  "dashboard",
			User:  currentUser(r).Name,
		}

		var err error
		if data.Signals, err = repo.Signals(r.Context()); err != nil {
			p.failure(r, w, err, "Unable to load signals.")
			return
		}

		p.render(r, w, http.StatusOK, &data)
	}
}

// saveForm bounds form data and validates the user-supplied resource ID.
func saveForm(p *Pages, destination string, maxBodySize int64, save func(*http.Request, string) (string, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := parseFormLimit(w, r, maxBodySize); err != nil {
			p.formProblem(r, w, http.StatusBadRequest, "Unable to read the submitted form.", nil)
			return
		}

		id := strings.TrimSpace(r.PostForm.Get("id"))

		token, err := save(r, id)
		if !finishSaveError(p, w, r, err) {
			return
		}
		if token != "" {
			p.showPingToken(w, r, token)
			return
		}

		if destination == "/" {
			p.redirect(w, r, signalListPath(r))
			return
		}

		p.redirect(w, r, scopePath(r)+destination)
	}
}

// finishSaveError writes a form error and reports whether saving succeeded.
func finishSaveError(p *Pages, w http.ResponseWriter, r *http.Request, err error) bool {
	if err == nil {
		return true
	}

	switch {
	case errors.Is(err, signal.ErrInvalid):
		writeInvalidSaveError(p, w, r, err)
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

// maxSignalFormBodySize accommodates URL-encoded descriptions and 32 Unicode labels.
const maxSignalFormBodySize = 256 * 1024

// SaveSignal parses and persists an interval-based or cron-based signal.
func SaveSignal(repo signal.SignalMutations, p *Pages) http.HandlerFunc {
	return saveForm(p, "/", maxSignalFormBodySize, func(r *http.Request, id string) (string, error) {
		schedule, err := scheduleFromForm(r.PostForm)
		if err != nil {
			return "", err
		}

		secure := r.PostForm.Get("secure") == "on"
		token, err := pingTokenFromForm(r.PostForm, secure)
		if err != nil {
			return "", err
		}
		var digest []byte
		if token != "" {
			digest = security.Digest(token)
		}

		alias, err := pingAliasFromForm(r.PostForm)
		if err != nil {
			return "", err
		}

		labels, err := labelsFromForm(r.PostForm)
		if err != nil {
			return "", err
		}

		_, err = repo.SaveSignal(r.Context(), signal.Record{
			ID:                id,
			PingAlias:         alias,
			Title:             r.PostForm.Get("title"),
			Description:       r.PostForm.Get("description"),
			Labels:            labels,
			Schedule:          schedule,
			StartImmediately:  r.PostForm.Get("start") == "now",
			Receivers:         r.PostForm["receiver"],
			DisabledReceivers: mutedFromForm(r.PostForm),
			Secure:            secure,
			PingTokenHash:     digest,
		})
		if err != nil {
			return "", err
		}

		return token, nil
	})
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

	grace, err := time.ParseDuration(form.Get("grace-period"))
	if err != nil {
		return schedule, signal.InvalidField("grace-period", "Enter a grace period such as 0s or 30s.")
	}
	schedule.GracePeriod = grace

	return schedule, nil
}

// Ping accepts GET and POST and returns plain-text responses without browser rendering.
func Ping(repo signal.Reporter) http.HandlerFunc {
	return pingHandler(repo.Ping)
}

// Fail accepts an explicit failure report using the same protocol as a successful ping.
func Fail(repo signal.Reporter) http.HandlerFunc {
	return pingHandler(repo.Fail)
}

// pingHandler handles the common public signal reporting protocol.
func pingHandler(report func(context.Context, string, string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")

		if r.Method != http.MethodGet && r.Method != http.MethodPost {
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		err := report(r.Context(), r.PathValue("id"), security.Bearer(r.Header.Values("Authorization")))

		if errors.Is(err, signal.ErrUnauthorized) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="Echo"`)
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if errors.Is(err, signal.ErrUnknown) {
			http.Error(w, "Not found", http.StatusNotFound)
			return
		}

		if err != nil {
			http.Error(w, "Ping unavailable", http.StatusServiceUnavailable)
			return
		}

		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK\n"))
	}
}

// CronPreview shows upcoming occurrences using the worker's schedule parser.
func CronPreview(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	s := signal.Schedule{
		Cron:     q.Get("cron"),
		Timezone: q.Get("timezone"),
	}

	var times []string
	now := time.Now()

	for range cronPreviewOccurrences {
		next, err := s.NextCron(now)
		if err != nil {
			response.Problem(w, http.StatusBadRequest, err.Error(), nil)
			return
		}
		times = append(times, next.Format("Mon 02 Jan 2006 15:04 MST"))
		now = next
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(times)
}
