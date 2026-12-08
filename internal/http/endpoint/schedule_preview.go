package endpoint

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/containeroo/echo/internal/http/response"
	"github.com/containeroo/echo/internal/signal"
)

// cronPreviewOccurrences sets the number of upcoming schedule occurrences shown.
const cronPreviewOccurrences = 3

// cronPreviewRun contains one expected ping and its grace-adjusted deadline.
type cronPreviewRun struct {
	// Expected is the scheduled ping instant.
	Expected time.Time `json:"expected"`
	// Deadline is the instant at which an absent ping becomes overdue.
	Deadline time.Time `json:"deadline"`
	// Month is the local abbreviated month.
	Month string `json:"month"`
	// Day is the local day of the month.
	Day string `json:"day"`
	// Year is the local calendar year.
	Year string `json:"year"`
	// Weekday is the local weekday name.
	Weekday string `json:"weekday"`
	// TimeLabel displays the expected local time and zone.
	TimeLabel string `json:"time_label"`
	// DeadlineLabel displays the deadline in the same timezone.
	DeadlineLabel string `json:"deadline_label"`
}

// CronPreview returns hypothetical future runs using the worker's cron parser.
func CronPreview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	q := r.URL.Query()
	q.Set("schedule", "cron")
	if !q.Has("grace-period") {
		q.Set("grace-period", "0s")
	}

	schedule, err := scheduleFromForm(q)
	if err != nil {
		writeCronPreviewError(w, err)
		return
	}
	if schedule.GracePeriod < 0 {
		writeCronPreviewError(w, signal.InvalidField("grace-period", "Grace period must be zero or greater."))
		return
	}

	runs, err := upcomingCronRuns(schedule, time.Now())
	if err != nil {
		writeCronPreviewError(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(runs)
}

// upcomingCronRuns calculates upcoming occurrences without changing persisted signal state.
func upcomingCronRuns(schedule signal.Schedule, after time.Time) ([]cronPreviewRun, error) {
	runs := make([]cronPreviewRun, 0, cronPreviewOccurrences)
	for range cronPreviewOccurrences {
		next, err := schedule.NextCron(after)
		if err != nil {
			return nil, err
		}
		deadline := next.Add(schedule.GracePeriod)
		runs = append(runs, cronPreviewRun{
			Expected:      next,
			Deadline:      deadline,
			Month:         next.Format("Jan"),
			Day:           next.Format("02"),
			Year:          next.Format("2006"),
			Weekday:       next.Format("Monday"),
			TimeLabel:     next.Format("15:04 MST"),
			DeadlineLabel: cronDeadlineLabel(next, deadline),
		})
		after = next
	}
	return runs, nil
}

// cronDeadlineLabel includes the date when the grace period crosses midnight and preserves sub-minute precision.
func cronDeadlineLabel(expected, deadline time.Time) string {
	layout := "15:04 MST"
	if deadline.Second() != 0 || deadline.Nanosecond() != 0 {
		layout = "15:04:05.999999999 MST"
	}
	if expected.Year() != deadline.Year() || expected.YearDay() != deadline.YearDay() {
		layout = "02 Jan 2006 " + layout
	}
	return deadline.Format(layout)
}

// writeCronPreviewError reports validation failures alongside their corresponding input.
func writeCronPreviewError(w http.ResponseWriter, err error) {
	if field, ok := errors.AsType[*signal.FieldError](err); ok {
		response.Problem(w, http.StatusBadRequest, field.Message, map[string]string{field.Field: field.Message})
		return
	}
	response.Problem(w, http.StatusBadRequest, err.Error(), nil)
}
