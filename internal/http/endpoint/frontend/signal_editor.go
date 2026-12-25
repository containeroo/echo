package frontend

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
)

// signalEditorQueries supplies the signal editor and its underlying monitoring page.
type signalEditorQueries interface {
	historyQueries
	signal.ReceiverQueries
}

// SignalForm renders the signal configuration dialog over its originating page.
func SignalForm(repo signalEditorQueries, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		editor := signalFormData{scope: group.FromContext(r.Context())}
		if !loadSignalEdit(repo, p, w, r, &editor) {
			return
		}
		var err error
		editor.Receivers, err = repo.Receivers(r.Context())
		if err != nil {
			p.failure(r, w, err, "Unable to load receivers.")
			return
		}
		editor.ReturnPath = signalListPath(r)
		if editor.SignalEdit != nil {
			editor.ReturnQuery = signalEditorQuery(r.URL.Query())
			if editor.ReturnQuery != "" {
				editor.ReturnPath = scopePath(r) + "/signals/" + editor.SignalEdit.PathIdentifier() + editor.ReturnQuery
				renderHistory(w, r, repo, p, editor.SignalEdit.ID, &editor)
				return
			}
		}
		// The aggregate dashboard reads only groups visible to the same authenticated actor.
		if editor.SignalEdit != nil && r.URL.Query().Get("from") == "all" {
			editor.ReturnPath = "/"
			editor.ReturnQuery = "?from=all"
			r = r.WithContext(group.WithScope(r.Context(), group.Scope{Actor: editor.scope.Actor}))
		}
		renderSignalDashboard(w, r, repo, p, &editor)
	}
}

// signalEditorQuery retains only known monitoring tabs and their associated filters.
func signalEditorQuery(values url.Values) string {
	tab := values.Get("tab")
	query := url.Values{}
	switch tab {
	case "overview", "sharing":
	case "executions":
		if window := values.Get("runs"); window != "" {
			query.Set("runs", window)
		}
	case "activity":
		for _, key := range []string{"kind", "q", "before", "start", "end", "period"} {
			if value := values.Get(key); value != "" {
				query.Set(key, value)
			}
		}
	default:
		return ""
	}
	query.Set("tab", tab)
	return "?" + query.Encode()
}

// savedSignalDestination resolves the persisted slug after saving, without treating a failed read as a failed write.
func savedSignalDestination(r *http.Request, repo signalSaveRepository, id string) string {
	if id == "" || signalEditorQuery(r.URL.Query()) == "" {
		return signalEditorDestination(r, id)
	}
	updated, err := repo.Signal(r.Context(), id)
	if err != nil {
		return signalListPath(r)
	}
	return signalEditorDestination(r, updated.Slug)
}

// signalEditorDestination constructs a local return URL from the saved browser slug.
func signalEditorDestination(r *http.Request, slug string) string {
	if query := signalEditorQuery(r.URL.Query()); slug != "" && query != "" {
		return scopePath(r) + "/signals/" + url.PathEscape(slug) + query
	}
	if slug != "" && r.URL.Query().Get("from") == "all" {
		return "/"
	}
	return signalListPath(r)
}

// loadSignalEdit loads the selected signal and switches the editor to edit mode.
func loadSignalEdit(repo signal.SignalQueries, p *Pages, w http.ResponseWriter, r *http.Request, data *signalFormData) bool {
	id := r.PathValue("id")
	if id == "" {
		return true
	}

	record, err := repo.SignalByPath(r.Context(), id)
	if errors.Is(err, signal.ErrUnknown) {
		p.Problem(r, w, http.StatusNotFound, "Signal not found.")
		return false
	}
	if err != nil {
		p.failure(r, w, err, "Unable to load signal.")
		return false
	}

	data.Inspect = record.Managed || strings.HasSuffix(r.URL.Path, "/view")
	suffix := "/edit"
	if data.Inspect {
		suffix = "/view"
	}
	if canonicalResourceRedirect(p, w, r, scopePath(r)+"/signals/"+record.PathIdentifier()+suffix) {
		return false
	}

	data.SignalEdit = &record
	data.Title = "Edit signal"
	if data.Inspect {
		data.Title = record.Title
	}

	return true
}
