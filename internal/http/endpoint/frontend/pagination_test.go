package frontend

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/accounts"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPaginate(t *testing.T) {
	t.Parallel()

	t.Run("render only the requested users while preserving approval choices", func(t *testing.T) {
		t.Parallel()
		pages, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
		require.NoError(t, err)
		data := usersData{Page: "users", Theme: pages.catalog[0], LocalLoginEnabled: true}
		for i := range 57 {
			data.Users = append(data.Users, accounts.LocalUser{Username: fmt.Sprintf("operator-%02d", i), Enabled: i != 0})
		}
		r := httptest.NewRequest(http.MethodGet, "/admin/users?users-page=2&users-sort=Username&users-desc=1", nil)
		paginate(r, &data)
		require.Len(t, data.Users, 25)
		assert.Equal(t, "operator-31", data.Users[0].Username)
		assert.Equal(t, "operator-07", data.Users[24].Username)
		assert.Contains(t, data.AccountNames, "operator-55")
		assert.NotContains(t, data.AccountNames, "operator-00")
		var body bytes.Buffer
		require.NoError(t, pages.templates["users"].ExecuteTemplate(&body, "base", &data))
		html := body.String()
		assert.Equal(t, 25, strings.Count(html, "data-resource-row"))
		assert.NotContains(t, html, "operator-55")
		assert.Contains(t, html, "26–50 of 57")
		assert.Contains(t, html, `data-sort-column="username"`)
		assert.Contains(t, html, `data-open-dialog="create-user"`)
		assert.Less(t, strings.Index(html, `data-pagination="users"`), strings.Index(html, `id="auth-heading"`))
	})

	t.Run("clamp independently and search the whole list", func(t *testing.T) {
		t.Parallel()
		data := usersData{}
		for i := range 57 {
			name := fmt.Sprintf("user-%02d", i)
			data.Users = append(data.Users, accounts.LocalUser{Username: name})
			data.Pending = append(data.Pending, name)
		}
		r := httptest.NewRequest(http.MethodGet, "/admin/users?users-q=USER-56&pending-page=99999999", nil)
		r.AddCookie(&http.Cookie{Name: sizeCookie, Value: "10"})
		paginate(r, &data)
		require.Len(t, data.Users, 1)
		assert.Equal(t, "user-56", data.Users[0].Username)
		assert.Equal(t, 57, data.List("users").Total)
		require.Len(t, data.Pending, 7)
		assert.Equal(t, 6, data.List("pending").Number)
		assert.Contains(t, data.List("pending").Previous, "users-q=USER-56")
	})

	t.Run("signal counts and labels include other pages", func(t *testing.T) {
		t.Parallel()
		data := dashboardData{}
		for i := range 57 {
			record := signal.Record{Title: fmt.Sprintf("job-%02d", i), Status: signal.Active, GracePeriod: time.Duration(i) * time.Minute}
			if i == 56 {
				record.Status = signal.Missing
				record.Labels = signal.Labels{"env": "prod"}
			}
			data.Signals = append(data.Signals, record)
		}
		r := httptest.NewRequest(http.MethodGet, "/?status=missing&label=%5B%22env%22%2C%22prod%22%5D&q=job&page=5", nil)
		paginate(r, &data)
		require.Len(t, data.Signals, 1)
		assert.Equal(t, "job-56", data.Signals[0].Title)
		assert.Equal(t, 56, data.Counts["active"])
		assert.Equal(t, "env=prod", data.LabelOptions[`["env","prod"]`])
		assert.Equal(t, 57, data.List("signals").Total)
		assert.Equal(t, 1, data.List("signals").Number)
	})

	t.Run("execution and metric pages preserve chart samples", func(t *testing.T) {
		t.Parallel()
		data := historyData{MetricCharts: []metricChart{{}}}
		data.Executions.Runs = make([]signal.Run, 43)
		data.MetricCharts[0].Samples = make([]signal.MetricSample, 57)
		r := httptest.NewRequest(http.MethodGet, "/?executions-page=2&metric-0-page=3", nil)
		r.AddCookie(&http.Cookie{Name: sizeCookie, Value: "50000"})
		paginate(r, &data)
		assert.Len(t, data.Executions.Runs, 18)
		assert.Len(t, data.MetricCharts[0].Reported, 7)
		assert.Len(t, data.MetricCharts[0].Samples, 57)
	})
}
