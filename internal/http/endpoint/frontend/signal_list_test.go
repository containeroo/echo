package frontend

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func BenchmarkSignalList(b *testing.B) {
	const recordCount = 100_000
	records := make([]signal.Record, recordCount)
	for i := range records {
		record := &records[i]
		record.Title = fmt.Sprintf("Database backup %06d", (i*7919)%recordCount)
		record.GroupName = "Infrastructure"
		record.Description = "Daily backup to object storage"
		record.Status = signal.Active
		if i%10 == 0 {
			record.Status = signal.Missing
		}
		record.Labels = signal.Labels{"environment": "production", "service": "postgres"}
		record.GracePeriod = time.Duration(i%60) * time.Minute
	}
	run := func(b *testing.B, query string) {
		r := httptest.NewRequest(http.MethodGet, "/?"+query, nil)
		b.ReportAllocs()
		for b.Loop() {
			v := dashboardData{Signals: records}
			paginate(r, &v)
			if len(v.Signals) != defaultPageSize {
				b.Fatal("unexpected page length")
			}
		}
	}
	b.Run("Search", func(b *testing.B) { run(b, "q=backup+000") })
	b.Run("Sort", func(b *testing.B) { run(b, "sort=Signal") })
	b.Run("FilterAndSort", func(b *testing.B) { run(b, "status=missing&sort=Grace") })
}

func TestSignalList(t *testing.T) {
	t.Parallel()

	t.Run("legacy and current sort keys preserve ties", func(t *testing.T) {
		t.Parallel()
		ping := time.Unix(100, 0)
		first, second, never := signal.Record{}, signal.Record{}, signal.Record{}
		first.Title, second.Title, never.Title = "B", "A", "Never"
		first.LastPing, second.LastPing = &ping, &ping
		rows := []signal.Record{first, never, second}
		v := dashboardData{Signals: rows}
		paginate(httptest.NewRequest(http.MethodGet, "/?sort=Last+ping", nil), &v)
		assert.Equal(t, []signal.Record{first, second, never}, v.Signals)
		v.Signals = rows
		paginate(httptest.NewRequest(http.MethodGet, "/?sort=last_ping&desc=1", nil), &v)
		assert.Equal(t, []signal.Record{never, first, second}, v.Signals)
		assert.Equal(t, []signal.Record{first, never, second}, rows)
	})

	t.Run("compare interval lengths numerically", func(t *testing.T) {
		t.Parallel()
		short, long, cron := signal.Record{}, signal.Record{}, signal.Record{}
		short.ExpectedEvery, long.ExpectedEvery, cron.Cron = 2*time.Minute, 10*time.Minute, "0 2 * * *"
		v := dashboardData{Signals: []signal.Record{long, short, cron}}
		paginate(httptest.NewRequest(http.MethodGet, "/?sort=schedule", nil), &v)
		assert.Equal(t, []signal.Record{cron, short, long}, v.Signals)
	})

	t.Run("count all signals before filtering by status and label", func(t *testing.T) {
		t.Parallel()
		rows := make([]signal.Record, 3)
		rows[0].Status, rows[1].Status, rows[2].Status = signal.Missing, signal.Active, signal.Missing
		rows[0].Labels = signal.Labels{"service": "db=primary"}
		rows[1].Labels = rows[0].Labels
		rows[2].Labels = signal.Labels{"service": "db"}
		v := dashboardData{Signals: rows}
		query := "/?status=missing&label=" + url.QueryEscape(`["service","db=primary"]`)
		paginate(httptest.NewRequest(http.MethodGet, query, nil), &v)
		require.Len(t, v.Signals, 1)
		assert.Equal(t, rows[0], v.Signals[0])
		assert.Equal(t, 2, v.Counts["missing"])
		assert.Equal(t, 3, v.Counts["total"])
		assert.Len(t, v.LabelOptions, 2)
	})

	t.Run("ignore malformed selectors", func(t *testing.T) {
		t.Parallel()
		filter := parseSignalFilter(url.Values{"status": {"unknown"}, "label": {`["env","prod","extra"]`}})
		assert.Empty(t, filter)
	})
}
