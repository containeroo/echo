package endpoint

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCronPreview(t *testing.T) {
	t.Parallel()

	t.Run("returns three occurrences and grace-adjusted deadlines", func(t *testing.T) {
		t.Parallel()
		query := url.Values{"cron": {"0 2 * * *"}, "timezone": {"UTC"}, "grace-period": {"5m"}}
		recorder := httptest.NewRecorder()
		CronPreview(recorder, httptest.NewRequest(http.MethodGet, "/preview?"+query.Encode(), nil))
		require.Equal(t, http.StatusOK, recorder.Code)
		assert.Equal(t, "no-store", recorder.Header().Get("Cache-Control"))
		var runs []cronPreviewRun
		require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &runs))
		require.Len(t, runs, 3)
		for _, run := range runs {
			assert.Equal(t, "02:00 UTC", run.TimeLabel)
			assert.Equal(t, "02:05 UTC", run.DeadlineLabel)
			assert.Equal(t, 5*time.Minute, run.Deadline.Sub(run.Expected))
		}
		assert.Equal(t, 24*time.Hour, runs[1].Expected.Sub(runs[0].Expected))
	})

	t.Run("empty grace means no grace period", func(t *testing.T) {
		t.Parallel()
		query := url.Values{"cron": {"0 2 * * *"}, "timezone": {"UTC"}, "grace-period": {""}}
		recorder := httptest.NewRecorder()
		CronPreview(recorder, httptest.NewRequest(http.MethodGet, "/preview?"+query.Encode(), nil))
		require.Equal(t, http.StatusOK, recorder.Code)
		var runs []cronPreviewRun
		require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &runs))
		require.Len(t, runs, 3)
		for _, run := range runs {
			assert.Equal(t, run.Expected, run.Deadline)
			assert.Equal(t, "02:00 UTC", run.DeadlineLabel)
		}
	})

	t.Run("invalid cron field", func(t *testing.T) {
		t.Parallel()
		assertCronPreviewError(t, "invalid", "UTC", "0s", "cron")
	})
	t.Run("invalid timezone field", func(t *testing.T) {
		t.Parallel()
		assertCronPreviewError(t, "0 2 * * *", "Unknown/Zone", "0s", "timezone")
	})
	t.Run("invalid grace field", func(t *testing.T) {
		t.Parallel()
		assertCronPreviewError(t, "0 2 * * *", "UTC", "invalid", "grace-period")
	})
	t.Run("negative grace field", func(t *testing.T) {
		t.Parallel()
		assertCronPreviewError(t, "0 2 * * *", "UTC", "-1s", "grace-period")
	})
}

// assertCronPreviewError verifies that preview validation identifies the expected field.
func assertCronPreviewError(t *testing.T, cron, timezone, grace, field string) {
	t.Helper()
	query := url.Values{"cron": {cron}, "timezone": {timezone}, "grace-period": {grace}}
	recorder := httptest.NewRecorder()
	CronPreview(recorder, httptest.NewRequest(http.MethodGet, "/preview?"+query.Encode(), nil))
	require.Equal(t, http.StatusBadRequest, recorder.Code)
	var problem struct {
		// Problems maps invalid form fields to their validation messages.
		Problems map[string]string `json:"problems"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &problem))
	assert.NotEmpty(t, problem.Problems[field])
}

func TestUpcomingCronRuns(t *testing.T) {
	t.Parallel()

	t.Run("deadline follows daylight saving transition", func(t *testing.T) {
		t.Parallel()
		schedule := signal.Schedule{
			Cron:        "55 1 * * *",
			Timezone:    "Europe/Zurich",
			GracePeriod: 10 * time.Minute,
		}
		runs, err := upcomingCronRuns(schedule, time.Date(2026, 3, 28, 23, 0, 0, 0, time.UTC))
		require.NoError(t, err)
		require.Len(t, runs, 3)
		assert.Equal(t, "01:55 CET", runs[0].TimeLabel)
		assert.Equal(t, "03:05 CEST", runs[0].DeadlineLabel)
		assert.Equal(t, 10*time.Minute, runs[0].Deadline.Sub(runs[0].Expected))
	})
	t.Run("deadline crosses calendar year and preserves seconds", func(t *testing.T) {
		t.Parallel()
		schedule := signal.Schedule{
			Cron:        "59 23 * * *",
			Timezone:    "UTC",
			GracePeriod: 90*time.Second + 500*time.Millisecond,
		}
		runs, err := upcomingCronRuns(schedule, time.Date(2026, 12, 31, 23, 0, 0, 0, time.UTC))
		require.NoError(t, err)
		require.Len(t, runs, 3)
		assert.Equal(t, "Dec", runs[0].Month)
		assert.Equal(t, "31", runs[0].Day)
		assert.Equal(t, "2026", runs[0].Year)
		assert.Equal(t, "Thursday", runs[0].Weekday)
		assert.Equal(t, "01 Jan 2027 00:00:30.5 UTC", runs[0].DeadlineLabel)
	})
}
