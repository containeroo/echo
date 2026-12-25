package frontend

import (
	"net/http"
	"net/url"
	"time"

	response "github.com/containeroo/echo/internal/http/response"
	"github.com/containeroo/echo/internal/signal"
)

// historyPeriod describes a rolling duration or a UTC calendar day.
type historyPeriod struct {
	// Key is the stable URL parameter.
	Key string
	// Label is shared by the trigger and quick range list.
	Label string
	// Duration is zero for calendar days.
	Duration time.Duration
}

// historyPeriods lists the quick ranges in display order.
var historyPeriods = []historyPeriod{
	{"15m", "Last 15 minutes", 15 * time.Minute},
	{"1h", "Last hour", time.Hour},
	{"6h", "Last 6 hours", 6 * time.Hour},
	{"24h", "Last 24 hours", 24 * time.Hour},
	{"7d", "Last 7 days", 7 * 24 * time.Hour},
	{"30d", "Last 30 days", 30 * 24 * time.Hour},
	{"today", "Today", 0},
	{"yesterday", "Yesterday", 0},
}

// HistoryPeriods exposes the supported presets to both history toolbars.
func (historyData) HistoryPeriods() []historyPeriod { return historyPeriods }

// historyWindow resolves relative filters once, using the server clock.
func historyWindow(values url.Values, now time.Time) (*signal.ActivityWindow, error) {
	key := values.Get("period")
	if key == "" {
		return activityWindow(values)
	}

	if values.Has("start") || values.Has("end") {
		return nil, signal.ErrInvalid
	}

	for _, period := range historyPeriods {
		if period.Key != key {
			continue
		}

		end := now.UTC().Truncate(time.Microsecond)
		if period.Duration > 0 {
			return &signal.ActivityWindow{From: end.Add(-period.Duration), Until: end}, nil
		}

		start := end.Truncate(24 * time.Hour)
		if key == "yesterday" {
			start = start.Add(-24 * time.Hour)
		}

		return &signal.ActivityWindow{
			From:  start,
			Until: start.Add(24 * time.Hour),
		}, nil
	}

	return nil, signal.ErrInvalid
}

// RangeLabel keeps the toolbar compact while distinguishing calendar years.
func (d historyData) RangeLabel() string {
	for _, period := range d.HistoryPeriods() {
		if d.Period == period.Key {
			return period.Label
		}
	}

	w := d.HistoryQuery.Window
	if w == nil {
		return "All time"
	}

	layout := "Jan 2, 15:04"
	if w.From.UTC().Year() != w.Until.UTC().Year() || w.From.UTC().Year() != time.Now().UTC().Year() {
		layout = "Jan 2, 2006 15:04"
	}

	return w.From.UTC().Format(layout) + " – " + w.Until.UTC().Format(layout)
}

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
	if err != nil || window == nil || !window.ValidBucket() {
		http.Error(w, "Invalid activity range", http.StatusBadRequest)
		return
	}

	counts, err := repo.ActivityCounts(r.Context(), id, *window)
	if err != nil {
		http.Error(w, "Activity unavailable", http.StatusInternalServerError)
		return
	}

	response.JSON(w, http.StatusOK, counts)
}

// availabilityDuration formats measured seconds for the day tooltip.
func availabilityDuration(seconds float64) string {
	if seconds > 0 && seconds < 1 {
		return "<1s"
	}

	return compactDuration(time.Duration(seconds * float64(time.Second)).Round(time.Second))
}
