package frontend

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
)

// historyQuery parses bounded, literal timeline filters and the exclusive cursor.
func historyQuery(values url.Values, id string) (signal.HistoryQuery, error) {
	kind := signal.HistoryFilter(values.Get("kind"))
	if kind == "" {
		kind = signal.HistorySignificant
	}

	if id == "" {
		id = values.Get("signal")
	}

	before, err := signal.ParseHistoryCursor(values.Get("before"))
	if err != nil {
		return signal.HistoryQuery{}, err
	}

	window, err := historyWindow(values, time.Now())
	if err != nil {
		return signal.HistoryQuery{}, err
	}

	q := signal.HistoryQuery{
		Window:   window,
		SignalID: id,
		Kind:     kind,
		Search:   strings.TrimSpace(values.Get("q")),
		Before:   before,
	}

	return q, q.Validate()
}

// historyLinks prepares prefix-independent query links while retaining only supported filters.
func historyLinks(data *historyData, q signal.HistoryQuery) {
	values := url.Values{"kind": {string(q.Kind)}}
	if data.Page == "signal-detail" {
		values.Set("tab", "activity")
	}

	if q.SignalID != "" && data.Page != "signal-detail" {
		values.Set("signal", q.SignalID)
	}

	if q.Search != "" {
		values.Set("q", q.Search)
	}

	if data.Period != "" {
		values.Set("period", data.Period)
	} else if q.Window != nil {
		values.Set("start", q.Window.StartText())
		values.Set("end", q.Window.EndText())
	}

	data.HistoryNewest = "?" + values.Encode()
	if data.Timeline.Next != "" {
		// Freeze rolling bounds while paging so midnight cannot change the result set.
		if data.Period != "" && q.Window != nil {
			values.Del("period")
			values.Set("start", q.Window.StartText())
			values.Set("end", q.Window.EndText())
		}
		values.Set("before", data.Timeline.Next)
		data.HistoryOlder = "?" + values.Encode()
	}
}

// historyQueries provides the authorized timeline and its signal context.
type historyQueries interface {
	signal.SignalQueries
	signal.HistoryRepository
	signal.ExecutionQueries
}

// History renders the authorized, paginated operational timeline.
func History(repo historyQueries, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		renderHistory(w, r, repo, p, "", nil)
	}
}

// SignalDetail renders a scoped signal overview and its timeline.
func SignalDetail(repo historyQueries, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		record, err := repo.SignalByPath(r.Context(), r.PathValue("id"))
		if errors.Is(err, signal.ErrUnknown) {
			p.Problem(r, w, http.StatusNotFound, "Signal not found.")
			return
		}
		if err != nil {
			p.failure(r, w, err, "Unable to load signal.")
			return
		}

		if r.URL.Query().Get("summary") == "activity" {
			activitySummary(w, r, repo, record.ID)
			return
		}
		renderHistory(w, r, repo, p, record.ID, nil)
	}
}

// renderHistory loads the selected timeline and optional signal overview.
func renderHistory(w http.ResponseWriter, r *http.Request, repo historyQueries, p *Pages, id string, editor *signalFormData) {
	q, err := historyQuery(r.URL.Query(), id)
	if err != nil {
		p.Problem(r, w, http.StatusBadRequest, "Invalid history filter or cursor.")
		return
	}

	data := historyData{
		Page:         "history",
		Title:        "History",
		User:         currentUser(r).Name,
		HistoryQuery: q,
		Period:       r.URL.Query().Get("period"),
		SignalEditor: editor,
	}

	if id == "" {
		data.Signals, err = repo.Signals(r.Context())
		if err != nil {
			p.failure(r, w, err, "Unable to load signals.")
			return
		}
	}

	if editor != nil {
		data.HistorySignal = editor.SignalEdit
	}
	if data.HistorySignal == nil && !loadHistorySignal(p, w, r, repo, &data, q.SignalID) {
		return
	}

	if !loadSignalOverview(p, w, r, repo, &data, id) {
		return
	}

	if id == "" || data.DetailTab == "activity" {
		data.Timeline, err = repo.History(r.Context(), q)
		if err != nil {
			p.failure(r, w, err, "Unable to load history.")
			return
		}
		historyLinks(&data, q)
	}

	p.render(r, w, http.StatusOK, &data)
}

// loadHistorySignal checks that the selected signal is accessible in the current scope.
func loadHistorySignal(p *Pages, w http.ResponseWriter, r *http.Request, repo signal.SignalQueries, data *historyData, id string) bool {
	if id == "" {
		return true
	}

	record, err := repo.Signal(r.Context(), id)
	if errors.Is(err, signal.ErrUnknown) {
		p.Problem(r, w, http.StatusNotFound, "Signal not found.")
		return false
	}
	if err != nil {
		p.failure(r, w, err, "Unable to load signal.")
		return false
	}

	data.HistorySignal = &record
	return true
}

// loadSignalOverview loads only the selected signal detail section.
func loadSignalOverview(
	p *Pages,
	w http.ResponseWriter,
	r *http.Request,
	repo historyQueries,
	data *historyData,
	id string,
) bool {
	if id == "" {
		return true
	}
	data.Page, data.Title = "signal-detail", data.HistorySignal.Title
	data.SharingEnabled = p.sharing != nil
	data.DetailTab = signalDetailTab(r.URL.Query())

	values := r.URL.Query()
	values.Set("tab", data.DetailTab)

	data.EditorQuery = signalEditorQuery(values)

	switch data.DetailTab {
	case "sharing":
		return p.loadSharing(w, r, data, repo)
	case "activity":
		return true
	case "overview":
		var err error
		data.Availability, err = repo.Availability(r.Context(), id)
		if err != nil {
			p.failure(r, w, err, "Unable to load signal availability.")
			return false
		}
		return true
	case "metrics":
		return loadMetricCharts(p, w, r, repo, data, id)
	case "executions":
		return loadExecutionHistory(p, w, r, repo, data, id)
	default:
		p.Problem(r, w, http.StatusBadRequest, "Invalid signal detail tab.")
		return false
	}
}

// signalDetailTab selects an explicit monitoring tab, defaulting to overview.
func signalDetailTab(values url.Values) string {
	if tab := values.Get("tab"); tab != "" {
		return tab
	}
	return "overview"
}

// loadExecutionHistory reads the selected execution statistics window.
func loadExecutionHistory(
	p *Pages,
	w http.ResponseWriter,
	r *http.Request,
	repo signal.ExecutionQueries,
	data *historyData,
	id string,
) bool {
	window := r.URL.Query().Get("runs")

	period, err := signal.ExecutionWindow(window)
	if err != nil {
		p.Problem(r, w, http.StatusBadRequest, "Invalid execution statistics window.")
		return false
	}

	history, err := repo.ExecutionHistory(r.Context(), id, window)
	if err != nil {
		p.failure(r, w, err, "Unable to load execution history.")
		return false
	}

	data.Executions = newExecutionHistoryView(history, history.Now.Add(-period))
	return true
}

// RetryNotification requeues an exhausted notification after group-manager authorization.
func RetryNotification(repo signal.HistoryRepository, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := parseForm(w, r, maxFormBodySize); err != nil {
			p.Problem(r, w, http.StatusBadRequest, "Invalid retry request.")
			return
		}

		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			p.Problem(r, w, http.StatusBadRequest, "Invalid delivery identifier.")
			return
		}

		err = repo.RetryDelivery(r.Context(), id)
		if errors.Is(err, group.ErrForbidden) {
			p.Problem(r, w, http.StatusForbidden, "Access denied.")
			return
		}
		if errors.Is(err, signal.ErrRetryUnavailable) || errors.Is(err, signal.ErrUnknown) {
			p.Problem(r, w, http.StatusConflict, "Notification is no longer eligible for retry.")
			return
		}
		if err != nil {
			p.failure(r, w, err, "Unable to retry notification.")
			return
		}

		p.redirect(w, r, scopePath(r)+"/history?kind=notification")
	}
}
