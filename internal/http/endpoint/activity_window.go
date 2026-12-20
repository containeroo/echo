package endpoint

import (
	"net/http"
	"net/url"
	"time"

	"github.com/containeroo/echo/internal/signal"
)

// activityWindow requires both boundaries whenever a date filter is supplied.
func activityWindow(values url.Values) (*signal.ActivityWindow, error) {
	if !values.Has("start") && !values.Has("end") {
		return nil, nil
	}

	start, err := time.Parse(time.RFC3339Nano, values.Get("start"))
	if err != nil {
		return nil, signal.ErrInvalid
	}

	end, err := time.Parse(time.RFC3339Nano, values.Get("end"))
	if err != nil {
		return nil, signal.ErrInvalid
	}

	window := signal.ActivityWindow{From: start, Until: end}
	if !window.Valid() {
		return nil, signal.ErrInvalid
	}
	return &window, nil
}

// activitySummary loads counts only when a visitor inspects a bar.
func activitySummary(w http.ResponseWriter, r *http.Request, repo signal.HistoryRepository, id string) {
	w.Header().Set("Cache-Control", "private, no-store")
	window, err := activityWindow(r.URL.Query())
	if err != nil || window == nil {
		http.Error(w, "Invalid activity range", http.StatusBadRequest)
		return
	}

	counts, err := repo.ActivityCounts(r.Context(), id, *window)
	if err != nil {
		http.Error(w, "Activity unavailable", http.StatusInternalServerError)
		return
	}
	apiJSON(w, http.StatusOK, counts)
}

// availabilityDuration formats measured seconds for the day tooltip.
func availabilityDuration(seconds float64) string {
	if seconds > 0 && seconds < 1 {
		return "<1s"
	}
	return compactDuration(time.Duration(seconds * float64(time.Second)).Round(time.Second))
}
