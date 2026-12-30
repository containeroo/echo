package frontend

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/containeroo/appkit/auth"
	"github.com/containeroo/echo/internal/accounts"
	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPages(t *testing.T) {
	t.Parallel()

	t.Run("setup", func(t *testing.T) {
		t.Parallel()

		renderTestPage(t, "setup")
	})

	t.Run("login", func(t *testing.T) {
		t.Parallel()

		renderTestPage(t, "login")
	})

	t.Run("dashboard", func(t *testing.T) {
		t.Parallel()

		renderTestPage(t, "dashboard")
	})

	t.Run("maintenance", func(t *testing.T) {
		t.Parallel()

		renderTestPage(t, "maintenance")
	})

	t.Run("receivers", func(t *testing.T) {
		t.Parallel()

		renderTestPage(t, "receivers")
	})

	t.Run("signal detail", func(t *testing.T) {
		t.Parallel()

		renderTestPage(t, "signal-detail")
	})

	t.Run("history", func(t *testing.T) {
		t.Parallel()

		renderTestPage(t, "history")
	})

	t.Run("users", func(t *testing.T) {
		t.Parallel()

		renderTestPage(t, "users")
	})

	t.Run("password", func(t *testing.T) {
		t.Parallel()

		renderTestPage(t, "password")
	})

	t.Run("error", func(t *testing.T) {
		t.Parallel()

		renderTestPage(t, "error")
	})

	t.Run("continue", func(t *testing.T) {
		t.Parallel()

		renderTestPage(t, "continue")
	})

	t.Run("not-found", func(t *testing.T) {
		t.Parallel()

		renderTestPage(t, "not-found")
	})

	t.Run("groups", func(t *testing.T) {
		t.Parallel()

		renderTestPage(t, "groups")
	})

	t.Run("group-settings", func(t *testing.T) {
		t.Parallel()

		renderTestPage(t, "group-settings")
	})

	t.Run("secrets", func(t *testing.T) {
		t.Parallel()

		renderTestPage(t, "secrets")
	})

	t.Run("api-docs", func(t *testing.T) {
		t.Parallel()

		renderTestPage(t, "api-docs")
	})

	t.Run("api-tokens", func(t *testing.T) {
		t.Parallel()

		renderTestPage(t, "api-tokens")
	})

	t.Run("ping-token", func(t *testing.T) {
		t.Parallel()

		renderTestPage(t, "ping-token")
	})
}

// renderTestPage renders the named page with the endpoint test dependencies.
func renderTestPage(t *testing.T, name string) {
	t.Helper()

	p, err := NewPages(testPagesConfig(t, "/signal", slog.Default(), ""))
	require.NoError(t, err)

	var body bytes.Buffer
	layout := layoutData{
		Page:  name,
		Theme: p.catalog[0],
		Mode:  auth.ModeLocal,
	}
	var data pageView = &layout
	switch name {
	case "dashboard":
		data = &dashboardData{layoutData: layout}
	case "maintenance":
		data = &maintenanceData{layoutData: layout}
	case "receivers":
		data = &receiversData{layoutData: layout, Presets: p.presets}
	case "signal-detail":
		data = &historyData{
			layoutData: layout,
			HistorySignal: &signal.Record{
				ID:      "slug",
				Title:   "Backup",
				GroupID: "group",
				Status:  signal.Waiting,
			},
		}
	case "history":
		data = &historyData{layoutData: layout}
	case "groups":
		data = &groupsData{layoutData: layout}
	case "group-settings":
		data = &groupSettingsData{layoutData: layout}
	case "users":
		data = &usersData{layoutData: layout}
	case "secrets":
		data = &secretsData{layoutData: layout}
	case "api-tokens":
		data = &tokenData{layoutData: layout}
	case "ping-token":
		data = &pingTokenData{layoutData: layout}
	case "password":
		data = &preferencesData{layoutData: layout, Themes: p.catalog}
	}
	require.NoError(t, p.templates[name].ExecuteTemplate(&body, "base", data))
	require.Contains(t, body.String(), "</html>")
}

func TestPingOffset(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "Now", pingOffset(300*time.Millisecond))
	assert.Equal(t, "12s ago", pingOffset(-12*time.Second))
	assert.Equal(t, "In 1h10m", pingOffset(time.Hour+10*time.Minute+9*time.Second))
	assert.Equal(t, "2d 3h ago", pingOffset(-51*time.Hour))
	assert.Equal(t, "In 1d", pingOffset(24*time.Hour))
}

func TestSignalDetailOverview(t *testing.T) {
	t.Parallel()

	p, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
	require.NoError(t, err)

	now := time.Date(2026, 12, 6, 13, 38, 54, 0, time.UTC)
	lastPing := now.Add(-12 * time.Second)
	nextExpected := now.Add(-2 * time.Second)
	from := now.Add(-time.Hour)
	percent := 75.0
	data := historyData{
		Page:      "signal-detail",
		Prefix:    "/echo",
		ScopePath: "/groups/hq",
		GroupID:   "hq",
		GroupSlug: "hq",
		PingBase:  "https://echo.example.com/echo",
		Theme:     p.catalog[0],
		Mode:      auth.ModeLocal,
		HistorySignal: &signal.Record{
			ID:            "signal-id",
			Slug:          "backup",
			GroupID:       "hq",
			GroupName:     "HQ",
			Title:         "Backup",
			Labels:        signal.Labels{"service": "postgres"},
			PingAlias:     "backup",
			Secure:        true,
			CanEdit:       true,
			Status:        signal.Missing,
			ObservedAt:    now,
			LastPing:      &lastPing,
			NextExpected:  &nextExpected,
			ExpectedEvery: 10 * time.Second,
			GracePeriod:   2 * time.Second,
			ReceiverBadges: []signal.ReceiverBadge{
				{
					ID:           "receiver-id",
					Name:         "Slack",
					SkipRestored: true,
					Icon:         "slack",
					Kind:         signal.ReceiverWebhook,
				},
			},
		},
		Availability: signal.Availability{
			From:      &from,
			Until:     now,
			Percent:   percent,
			Incidents: 1,
			Days: []signal.AvailabilityDay{
				{
					From:         from,
					Until:        now,
					MeasuredFrom: &from,
					Percent:      &percent,
				},
			},
		},
		HistoryQuery: signal.HistoryQuery{
			Kind: signal.HistorySignificant,
		},
		Timeline: signal.HistoryPage{
			Entries: []signal.HistoryEntry{
				{
					At:       now,
					SignalID: "signal-id",
					GroupID:  "hq",
					Title:    "Backup",
					Kind:     signal.EventMissing,
				},
			},
		},
	}
	var body bytes.Buffer
	require.NoError(t, p.templates["signal-detail"].ExecuteTemplate(&body, "base", data))
	require.Contains(t, body.String(), `data-copy="https://echo.example.com/echo/ping/backup"`)
	require.Contains(t, body.String(), `data-copy="https://echo.example.com/echo/ping/signal-id"`)
	require.Contains(t, body.String(), `href="/echo/groups/hq/signals/backup/view"`)
	assert.Contains(t, body.String(), "12s ago")
	assert.Contains(t, body.String(), `data-tooltip="2026-12-06 13:38:42 UTC"`)
	assert.Contains(t, body.String(), `href="/echo/groups/hq/receivers/receiver-id"`)
	assert.Contains(t, body.String(), "Missing only")
	assert.Contains(t, body.String(), `aria-label="1 label for Backup"`)
	assert.Contains(t, body.String(), "Grace period")
	require.Contains(t, body.String(), "Overdue · grace expired 13:38:54")
	require.Contains(t, body.String(), "25.00% downtime")
	require.Contains(t, body.String(), `href="?tab=activity&amp;kind=all&amp;start=2026-12-06T12%3a38%3a54Z&amp;end=2026-12-06T13%3a38%3a54Z"`)
	require.Contains(t, body.String(), "Availability <strong>75.00%</strong>")
	require.Contains(t, body.String(), `Measured coverage <strong>1h</strong>`)
	require.NotContains(t, body.String(), `<th scope="col">Signal</th>`)
	require.NotContains(t, body.String(), `aria-label="Execution history"`)
	require.NotContains(t, body.String(), `data-history-filters`)
	require.Contains(t, body.String(), `aria-label="Signal configuration"`)

	t.Run("waiting for the first ping", func(t *testing.T) {
		view := data
		record := *data.HistorySignal
		record.Status = signal.Waiting
		record.LastPing = nil
		record.NextExpected = nil
		record.ReceiverBadges = nil
		view.HistorySignal = &record
		view.Availability.From = nil
		var page bytes.Buffer
		require.NoError(t, p.templates["signal-detail"].ExecuteTemplate(&page, "base", view))
		assert.Contains(t, page.String(), "Awaiting first ping")
		assert.Contains(t, page.String(), "No receivers assigned.")
		assert.NotContains(t, page.String(), `class="availability-bars"`)
	})

	t.Run("managed signals allow pausing but prevent editing", func(t *testing.T) {
		view := data
		record := *data.HistorySignal
		record.Managed = true
		view.HistorySignal = &record
		var page bytes.Buffer
		require.NoError(t, p.templates["signal-detail"].ExecuteTemplate(&page, "base", view))
		assert.Contains(t, page.String(), `aria-description="Managed by configuration"`)
		assert.Contains(t, page.String(), `data-open-dialog="pause-signal"`)
		assert.NotContains(t, page.String(), `/signals/backup/edit`)
	})

	t.Run("read-only actions have no submission targets", func(t *testing.T) {
		view := data
		record := *data.HistorySignal
		record.CanEdit = false
		view.HistorySignal = &record
		var page bytes.Buffer
		require.NoError(t, p.templates["signal-detail"].ExecuteTemplate(&page, "base", view))
		assert.Contains(t, page.String(), `permission to pause this signal`)
		assert.Contains(t, page.String(), `permission to edit this signal`)
		assert.NotContains(t, page.String(), `/signals/backup/pause`)
		assert.NotContains(t, page.String(), `/signals/backup/edit`)

		page.Reset()
		record.Status = signal.Paused
		record.PauseUntil = &now
		require.NoError(t, p.templates["signal-detail"].ExecuteTemplate(&page, "base", view))
		assert.Contains(t, page.String(), `permission to resume this signal`)
		assert.Contains(t, page.String(), `data-pause-until=`)
		assert.NotContains(t, page.String(), `/signals/backup/resume`)
	})

	body.Reset()
	data.DetailTab = "executions"
	data.Executions.Range = "30d"
	require.NoError(t, p.templates["signal-detail"].ExecuteTemplate(&body, "base", data))
	assert.Contains(t, body.String(), "No executions recorded")
	assert.Contains(t, body.String(), `data-copy="https://echo.example.com/echo/ping/backup/start"`)
	assert.NotContains(t, body.String(), `class="execution-statistics"`)
	assert.NotContains(t, body.String(), `aria-label="Signal configuration"`)
	assert.NotContains(t, body.String(), `data-history-filters`)

	// The reset is available to editors only when detection is enabled, even without retained runs.
	body.Reset()
	data.HistorySignal.Degradation.Percent = 50
	require.NoError(t, p.templates["signal-detail"].ExecuteTemplate(&body, "base", data))
	assert.Contains(t, body.String(), `data-open-dialog="reset-runtime-baseline"`)
	assert.Contains(t, body.String(), `action="/echo/groups/hq/signals/backup/reset-runtime-baseline"`)
	assert.Contains(t, body.String(), `name="runs" value="30d"`)

	body.Reset()
	data.HistorySignal.CanEdit = false
	require.NoError(t, p.templates["signal-detail"].ExecuteTemplate(&body, "base", data))
	assert.NotContains(t, body.String(), `data-open-dialog="reset-runtime-baseline"`)
	assert.NotContains(t, body.String(), `id="reset-runtime-baseline"`)
	data.HistorySignal.CanEdit = true

	body.Reset()
	data.DetailTab = "activity"
	data.HistoryQuery.Window = &signal.ActivityWindow{From: from, Until: now}
	require.NoError(t, p.templates["signal-detail"].ExecuteTemplate(&body, "base", data))
	activityRoot := parseRenderedHTML(t, body.String())
	requireElement(t, activityRoot, "input", map[string]string{"type": "hidden", "name": "tab", "value": "activity"})
	requireElement(t, activityRoot, "input", map[string]string{"type": "hidden", "name": "start", "value": "2026-12-06T12:38:54Z"})
	requireElement(t, activityRoot, "input", map[string]string{"type": "hidden", "name": "end", "value": "2026-12-06T13:38:54Z"})
	data.HistoryQuery.Window = nil
	assert.Contains(t, body.String(), `data-history-filters`)
	assert.NotContains(t, body.String(), `aria-label="Execution history"`)
	assert.NotContains(t, body.String(), `aria-label="Signal configuration"`)

	body.Reset()
	data.Page = "history"
	require.NoError(t, p.templates["history"].ExecuteTemplate(&body, "base", data))
	assert.Contains(t, body.String(), `>Signal</th>`)
}

func TestNewPagesConfig(t *testing.T) {
	t.Parallel()

	t.Run("requires resource dependencies", func(t *testing.T) {
		t.Parallel()
		cfg := testPagesConfig(t, "/echo", slog.Default(), "https://echo.example.org")
		cfg.Groups = nil
		_, err := NewPages(cfg)
		require.Error(t, err)
	})

	t.Run("prefix is applied once", func(t *testing.T) {
		t.Parallel()
		cfg := testPagesConfig(t, "/echo", slog.Default(), "https://echo.example.org/echo/")
		cfg.IngestionPublicURL = "https://reports.example.org"
		pages, err := NewPages(cfg)
		require.NoError(t, err)
		require.Equal(t, "https://echo.example.org/echo", pages.publicURL)
		require.Equal(t, "https://reports.example.org/echo", pages.pingBase)
	})
}

func TestDashboardLabels(t *testing.T) {
	t.Parallel()
	p, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
	require.NoError(t, err)
	data := dashboardData{
		Page: "dashboard", Prefix: "/echo", Theme: p.catalog[0],
		Groups: []group.Group{{ID: "infra", Slug: "infrastructure", Name: "Infrastructure", Role: group.Manager}},
		Signals: []signal.Record{
			{ID: "backup", Title: "PostgreSQL backup", GroupID: "infra", Managed: true, Status: signal.Active, Labels: signal.Labels{"environment": "production", "service": "postgres"}},
			{ID: "other", Title: "Watchdog", GroupID: "infra", Status: signal.Waiting},
		},
	}
	var body bytes.Buffer
	require.NoError(t, p.templates["dashboard"].ExecuteTemplate(&body, "base", &data))
	root := parseRenderedHTML(t, body.String())
	requireElement(t, root, "button", map[string]string{"popovertarget": "labels-backup", "aria-label": "2 labels for PostgreSQL backup"})
	requireElement(t, root, "div", map[string]string{"id": "labels-backup", "popover": "auto"})
	requireElement(t, root, "button", map[string]string{"data-label-key": "environment", "data-label-value": "production"})
	assert.NotContains(t, body.String(), "labels-other")
}

func TestGroupBrowserLinks(t *testing.T) {
	t.Parallel()
	p, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
	require.NoError(t, err)
	id := "3bd0b52b-c198-425a-ba1c-3606c75d7e6e"
	data := dashboardData{
		Page:   "dashboard",
		Prefix: "/echo",
		Theme:  p.catalog[0],
		Groups: []group.Group{{
			ID:   id,
			Name: "HQ",
			Slug: "hq",
			Role: group.Manager,
		}},
		Signals: []signal.Record{{
			ID:        "signal",
			Slug:      "backup",
			GroupID:   id,
			GroupName: "HQ",
			Title:     "Backup",
			Status:    signal.Active,
			CanEdit:   true,
			Receivers: []string{"receiver"},
			ReceiverBadges: []signal.ReceiverBadge{{
				ID:   "receiver",
				Name: "Slack",
				Kind: signal.ReceiverWebhook,
				Icon: "slack",
			}},
		}},
	}
	var body bytes.Buffer
	require.NoError(t, p.templates["dashboard"].ExecuteTemplate(&body, "base", &data))
	root := parseRenderedHTML(t, body.String())
	requireElement(t, root, "a", map[string]string{"href": "/echo/groups/hq/signals/backup"})
	requireElement(t, root, "a", map[string]string{"href": "/echo/groups/hq/signals/backup/edit?from=all"})
	requireElement(t, root, "button", map[string]string{"data-receiver-url": "/echo/api/v1/groups/" + id + "/signals/signal/receivers/receiver"})
}

func TestSignalDetailTab(t *testing.T) {
	t.Parallel()

	t.Run("defaults to overview", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "overview", signalDetailTab(url.Values{}))
	})
	t.Run("requires an explicit executions tab", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "overview", signalDetailTab(url.Values{"runs": {"7d"}}))
	})
	t.Run("requires an explicit activity tab", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "overview", signalDetailTab(url.Values{"kind": {"ping"}, "runs": {"30d"}}))
		assert.Equal(t, "overview", signalDetailTab(url.Values{"before": {"cursor"}}))
	})
	t.Run("explicit tab takes precedence", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "overview", signalDetailTab(url.Values{"tab": {"overview"}, "kind": {"ping"}}))
	})
	t.Run("activity pagination retains tab", func(t *testing.T) {
		t.Parallel()
		data := historyData{Page: "signal-detail", Timeline: signal.HistoryPage{Next: "cursor"}}
		historyLinks(&data, signal.HistoryQuery{
			Kind:     signal.HistorySignificant,
			SignalID: "internal-id",
			Search:   "backup",
		})
		assert.Equal(t, "?kind=significant&q=backup&tab=activity", data.HistoryNewest)
		assert.Equal(t, "?before=cursor&kind=significant&q=backup&tab=activity", data.HistoryOlder)
	})
}

func TestMaintenanceDuration(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "1m", maintenanceDuration(time.Minute))
	assert.Equal(t, "1 day", maintenanceDuration(24*time.Hour))
	assert.Equal(t, "30 days", maintenanceDuration(30*24*time.Hour))
	assert.Equal(t, "25h30m", maintenanceDuration(25*time.Hour+30*time.Minute))
}

func TestCompactDuration(t *testing.T) {
	t.Parallel()

	t.Run("zero", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "0s", compactDuration(0))
	})
	t.Run("whole units", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "1m", compactDuration(time.Minute))
		assert.Equal(t, "2h", compactDuration(2*time.Hour))
		assert.Equal(t, "1h30m", compactDuration(90*time.Minute))
	})
	t.Run("fractional units", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "1m0.5s", compactDuration(time.Minute+500*time.Millisecond))
		assert.Equal(t, "10s", compactDuration(10*time.Second))
	})
}

func TestEnhancedFormRedirect(t *testing.T) {
	t.Parallel()

	p := &Pages{prefix: "/echo"}
	t.Run("explicit acknowledgement includes route prefix", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest(http.MethodPost, "/groups/hq/signals", nil)
		r.Header.Set("Accept", "application/json")
		r.Header.Set("X-Echo-Form", "1")
		w := httptest.NewRecorder()
		p.redirect(w, r, "/groups/hq/signals")

		assert.Equal(t, http.StatusOK, w.Code)
		assert.JSONEq(t, `{"redirect":"/echo/groups/hq/signals"}`, w.Body.String())
		assert.Empty(t, w.Header().Get("Location"))
		assert.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
	})

	t.Run("ordinary form keeps redirect", func(t *testing.T) {
		t.Parallel()

		r := httptest.NewRequest(http.MethodPost, "/groups/hq/signals", nil)
		w := httptest.NewRecorder()
		p.redirect(w, r, "/groups/hq/signals")

		assert.Equal(t, http.StatusSeeOther, w.Code)
		assert.Equal(t, "/groups/hq/signals", w.Header().Get("Location"))
	})
}

func TestStorageDashboard(t *testing.T) {
	t.Parallel()
	p, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
	require.NoError(t, err)
	data := maintenanceData{
		Page: "maintenance", Prefix: "/echo", Theme: p.catalog[0], Mode: auth.ModeLocal,
		Maintenance: maintenance.Status{PendingGeneral: 2, Policy: maintenance.DefaultPolicy()},
		Storage: &maintenance.Storage{
			Size: "245 MB", DailyChange: "12 MB",
			Tables: []maintenance.TableStorage{{Name: "Signal events", Rows: 4200, Size: "17 MB"}},
		},
	}
	var body bytes.Buffer
	require.NoError(t, p.templates["maintenance"].ExecuteTemplate(&body, "base", &data))
	assert.Contains(t, body.String(), "245 MB")
	assert.Contains(t, body.String(), "12 MB")
	assert.Contains(t, body.String(), "4200")
	assert.Contains(t, body.String(), "Cleanup pending")
	assert.Contains(t, body.String(), "/echo/maintenance?oldest=1#storage")
	assert.Contains(t, body.String(), "Storage by history type")
	assert.Contains(t, body.String(), "Maintenance has not run yet.")
	assert.NotContains(t, body.String(), "Cleanup counts")

	started := time.Now().UTC()
	finished := started.Add(time.Second)
	data.Maintenance = maintenance.Status{
		State: maintenance.Completed, Started: &started, Finished: &finished,
		Policy: maintenance.DefaultPolicy(),
	}

	body.Reset()
	require.NoError(t, p.templates["maintenance"].ExecuteTemplate(&body, "base", &data))
	assert.Contains(t, body.String(), `data-state="completed"`)
	assert.Contains(t, body.String(), "Cleanup counts")
	assert.NotContains(t, body.String(), "Maintenance has not run yet.")
}

func TestElapsedRuntime(t *testing.T) {
	t.Parallel()

	start := time.Unix(100, 0)
	assert.Equal(t, "—", elapsedRuntime(nil, start))
	assert.Equal(t, "0s", elapsedRuntime(&start, start.Add(-time.Second)))
	assert.Equal(t, "1m1s", elapsedRuntime(&start, start.Add(time.Minute+600*time.Millisecond)))
}

func TestResourceIndicators(t *testing.T) {
	t.Parallel()
	p, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
	require.NoError(t, err)
	var body bytes.Buffer
	dashboard := dashboardData{
		Page: "dashboard", Theme: p.catalog[0], GroupID: "hq",
		Signals: []signal.Record{{
			ID: "watchdog", Title: "prometheus-watchdog", Status: signal.Active, GroupID: "hq",
			Managed: true, Secure: true, Description: "Prometheus heartbeat",
		}},
	}
	require.NoError(t, p.templates["dashboard"].ExecuteTemplate(&body, "base", &dashboard))
	root := parseRenderedHTML(t, body.String())
	requireElement(t, root, "a", map[string]string{"title": "Prometheus heartbeat"})
	requireElement(t, root, "span", map[string]string{"data-tooltip": "Managed by configuration", "tabindex": "0"})
	requireElement(t, root, "span", map[string]string{"data-tooltip": "Bearer token required"})
	assert.NotContains(t, body.String(), `data-tooltip="Global config"`)

	body.Reset()
	receivers := receiversData{
		Page: "receivers", GroupID: "hq", Theme: p.catalog[0],
		Receivers: []signal.ReceiverMetadata{{
			ID: "slack", Name: "Slack", Icon: "slack", Kind: signal.ReceiverWebhook, Managed: true,
		}},
	}
	require.NoError(t, p.templates["receivers"].ExecuteTemplate(&body, "base", &receivers))
	root = parseRenderedHTML(t, body.String())
	requireElement(t, root, "span", map[string]string{"data-tooltip": "Managed by configuration", "role": "img"})
	requireElement(t, root, "span", map[string]string{"data-tooltip": "Global config", "tabindex": "0"})
}

func TestUsersLinkedIdentities(t *testing.T) {
	t.Parallel()
	p, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
	require.NoError(t, err)

	render := func(t *testing.T, mode auth.Mode, label string) {
		t.Helper()
		data := usersData{
			Page: "users", Theme: p.catalog[0], Mode: mode,
			Links: []accounts.IdentityLink{{Username: "operator", Subject: "external-operator"}},
		}
		var body bytes.Buffer
		require.NoError(t, p.templates["users"].ExecuteTemplate(&body, "base", &data))
		requireElement(t, parseRenderedHTML(t, body.String()), "td", map[string]string{"data-label": label})
	}
	t.Run("OIDC", func(t *testing.T) { render(t, auth.ModeOIDC, "OIDC subject") })
	t.Run("proxy", func(t *testing.T) { render(t, auth.ModeProxy, "Proxy username") })
}

func TestManagedSecretIndicator(t *testing.T) {
	t.Parallel()
	p, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
	require.NoError(t, err)
	data := secretsData{
		Page: "secrets", Theme: p.catalog[0], Global: true, Admin: true,
		Secrets: []secret.Entry{{Name: "slack-token", Source: "env", Managed: true}},
	}
	var body bytes.Buffer
	require.NoError(t, p.templates["secrets"].ExecuteTemplate(&body, "base", &data))
	root := parseRenderedHTML(t, body.String())
	requireElement(t, root, "span", map[string]string{
		"role": "img", "tabindex": "0", "aria-label": "Managed by configuration", "data-tooltip": "Managed by configuration",
	})
	assert.NotContains(t, body.String(), "data-open-dialog=\"edit-secret-slack-token\"")
}

func TestDashboardSelection(t *testing.T) {
	t.Parallel()

	pages, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
	require.NoError(t, err)
	data := dashboardData{
		Page: "dashboard", Prefix: "/echo", ScopePath: "/groups/infra", GroupID: "infra", Theme: pages.catalog[0],
		Groups: []group.Group{
			{ID: "infra", Name: "Infrastructure", Role: group.Manager},
			{ID: "managed", Name: "Target", Role: group.Manager},
			{ID: "member", Name: "Restricted", Role: group.Member},
		},
		Signals: []signal.Record{{ID: "backup", GroupID: "infra", Title: "Backup", CanEdit: true, Status: signal.Active}},
	}
	render := func() string {
		var body bytes.Buffer
		require.NoError(t, pages.templates["dashboard"].ExecuteTemplate(&body, "base", &data))
		return body.String()
	}
	assert.NotContains(t, render(), "data-select-mode")
	data.CanWrite = true
	member := render()
	assert.Contains(t, member, `data-bulk-id="backup"`)
	assert.Contains(t, member, `data-base="/echo/groups/infra/signals"`)
	assert.NotContains(t, member, `data-action="move"`)

	data.CanManage = true
	manager := render()
	assert.Contains(t, manager, `data-action="move"`)
	assert.Contains(t, manager, `<option value="managed">Target</option>`)
	assert.NotContains(t, manager, `<option value="member">`)
	assert.NotContains(t, manager, `<option value="infra">`)
}
