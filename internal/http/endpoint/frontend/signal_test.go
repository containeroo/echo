package frontend

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	ingestionendpoint "github.com/containeroo/echo/internal/http/endpoint/ingestion"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSignalEditForm(t *testing.T) {
	t.Parallel()

	p, err := NewPages(testPagesConfig(t, "/hb", slog.Default(), ""))
	require.NoError(t, err)

	t.Run("signal schedule and assignments", func(t *testing.T) {
		t.Parallel()

		var body bytes.Buffer
		data := signalFormData{
			Prefix:   "/hb",
			PingBase: "/hb",
			SignalEdit: &signal.Record{
				ID:          "backup",
				Title:       "Nightly backup",
				Description: "Daily backup",
				Labels:      signal.Labels{"service": "postgresql"},
				Secure:      true,
				Receivers:   []string{"ops"},
				Cron:        "0 8 * * 1",
				Timezone:    "Europe/Zurich",
				GracePeriod: time.Minute,
			},
			Receivers: []signal.ReceiverMetadata{
				{
					ID:   "ops",
					Name: "Operations",
					Kind: signal.ReceiverWebhook,
					Icon: "slack",
				},
				{
					ID:      "other",
					Name:    "Email alerts",
					Kind:    signal.ReceiverEmail,
					GroupID: "group",
				},
			},
		}
		renderErr := p.templates["dashboard"].ExecuteTemplate(&body, "signal-editor", data)
		require.NoError(t, renderErr)

		root := parseRenderedHTML(t, body.String())
		requireElement(
			t,
			root,
			"input",
			map[string]string{"id": "permanent-ping", "value": "/hb/ping/backup"},
		)

		assert.Contains(t, body.String(), `>Daily backup</textarea>`)

		requireElement(
			t,
			root,
			"input",
			map[string]string{"name": "label_key", "value": "service"},
		)
		requireElement(
			t,
			root,
			"input",
			map[string]string{"name": "label_value", "value": "postgresql"},
		)

		assert.Contains(t, body.String(), `Append /fail`)

		customPing := requireElement(
			t,
			root,
			"input",
			map[string]string{
				"name": "custom_ping",
				"type": "checkbox",
			},
		)

		assert.False(t, hasAttribute(customPing, "checked"))

		alias := requireElement(t, root, "div", map[string]string{"data-ping-alias": ""})

		assert.True(t, hasAttribute(alias, "hidden"))

		cron := requireElement(
			t,
			root,
			"input",
			map[string]string{"name": "schedule", "value": "cron"},
		)

		assert.True(t, hasAttribute(cron, "checked"))

		interval := requireElement(
			t,
			root,
			"input",
			map[string]string{
				"name":  "schedule",
				"value": "interval",
			},
		)

		assert.False(t, hasAttribute(interval, "checked"))

		requireElement(
			t,
			root,
			"input",
			map[string]string{"name": "timezone", "value": "Europe/Zurich"},
		)
		requireElement(
			t,
			root,
			"input",
			map[string]string{"name": "grace-period", "value": "1m0s"},
		)

		secure := requireElement(
			t,
			root,
			"input",
			map[string]string{"name": "secure", "type": "checkbox", "role": "switch"},
		)

		assert.True(t, hasAttribute(secure, "checked"))

		token := requireElement(
			t,
			root,
			"select",
			map[string]string{"name": "token_action"},
		)
		requireElement(t, token, "option", map[string]string{"value": "keep"})

		assert.Contains(t, body.String(), "Keep existing token")

		ops := requireElement(
			t,
			root,
			"input",
			map[string]string{"name": "receiver", "value": "ops"},
		)

		assert.True(t, hasAttribute(ops, "checked"))

		other := requireElement(
			t,
			root,
			"input",
			map[string]string{"name": "receiver", "value": "other"},
		)

		assert.False(t, hasAttribute(other, "checked"))

		choices := requireElement(t, root, "fieldset", map[string]string{"class": "receiver-choices"})
		requireElement(t, choices, "small", map[string]string{"class": "receiver-choice-scope"})
		requireElement(t, choices, "img", map[string]string{"src": "/hb/static/icons/slack.svg"})
		requireElement(t, choices, "img", map[string]string{"src": "/hb/static/icons/mail.svg"})
		requireElement(t, root, "output", map[string]string{"data-receiver-count": ""})
	})
}

func TestInvalidSignalInterval(t *testing.T) {
	t.Parallel()

	t.Run("InvalidSignalInterval", func(t *testing.T) {
		t.Parallel()

		form := url.Values{
			"id":           {"watchdog"},
			"every":        {"bad"},
			"grace-period": {"0s"},
		}
		req := httptest.NewRequest(http.MethodPost, "/signals", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		w := httptest.NewRecorder()
		SaveSignal(nil, &Pages{})(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)

		expectedJSON := `{"error":"Enter an interval such as 5m or 1h.","problems":{"every":"Enter an interval such as 5m or 1h."}}`
		require.JSONEq(t, expectedJSON, w.Body.String())
	})
}

func TestDashboardSchedule(t *testing.T) {
	t.Parallel()

	p, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
	require.NoError(t, err)

	expected := time.Date(2026, time.December, 20, 1, 0, 0, 0, time.UTC)
	data := dashboardData{
		Page:  "dashboard",
		Theme: p.catalog[0],
		Signals: []signal.Record{{
			Status:       "active",
			NextExpected: &expected,
			Cron:         "0 2 * * *",
			Timezone:     "Europe/Zurich",
			GracePeriod:  30 * time.Minute,
		}},
	}

	var body bytes.Buffer
	require.NoError(t, p.templates["dashboard"].ExecuteTemplate(&body, "base", data))

	root := parseRenderedHTML(t, body.String())
	requireElement(t, root, "td", map[string]string{
		"data-label":    "Schedule",
		"data-schedule": "0 2 * * *",
		"data-timezone": "Europe/Zurich",
		"data-expected": "2026-12-20T01:00:00Z",
		"data-deadline": "2026-12-20T01:30:00Z",
	})
	requireElement(t, root, "td", map[string]string{"data-label": "Grace"})
}

func TestDashboardPingURL(t *testing.T) {
	t.Parallel()

	p, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
	require.NoError(t, err)

	t.Run("custom ping path copies the full URL", func(t *testing.T) {
		t.Parallel()

		var body bytes.Buffer
		data := dashboardData{
			Page:     "dashboard",
			Prefix:   "/echo",
			PingBase: "https://echo.example.com/echo",
			Theme:    p.catalog[0],
			Signals: []signal.Record{
				{
					ID:        "permanent-id",
					PingAlias: "nightly-backup",
					Title:     "Backup",
					Status:    "active",
					ReceiverBadges: []signal.ReceiverBadge{
						{
							ID:   "slack",
							Name: "Slack",
							Kind: signal.ReceiverWebhook,
							Icon: "slack",
						},
						{
							ID:   "email",
							Name: "Email",
							Kind: signal.ReceiverEmail,
							Icon: "removed-icon",
						},
					},
				},
			},
		}
		require.NoError(t, p.templates["dashboard"].ExecuteTemplate(&body, "base", data))

		root := parseRenderedHTML(t, body.String())
		requireElement(t, root, "button", map[string]string{
			"type":       "button",
			"data-copy":  "https://echo.example.com/echo/ping/nightly-backup",
			"aria-label": "Copy ping URL for Backup",
			"title":      "Copy ping URL",
		})
		receiver := requireElement(t, root, "span", map[string]string{
			"role":         "img",
			"aria-label":   "Slack · Enabled",
			"data-tooltip": "Slack · Enabled",
			"tabindex":     "0",
		})
		requireElement(t, receiver, "img", map[string]string{"src": "/echo/static/icons/slack.svg"})
		requireElement(t, root, "img", map[string]string{"src": "/echo/static/icons/mail.svg"})
		assert.Nil(t, findElement(root, "span", map[string]string{"class": "receiver-label"}))

		edit := findElement(root, "a", map[string]string{"aria-label": "Edit signal Backup"})
		assert.Nil(t, edit)
	})

	t.Run("editable muted receiver has a scoped control", func(t *testing.T) {
		t.Parallel()
		var body bytes.Buffer
		data := dashboardData{
			Page:   "dashboard",
			Prefix: "/echo",
			Theme:  p.catalog[0],
			Signals: []signal.Record{{
				ID:                "signal",
				GroupID:           "hq",
				Title:             "Backup",
				Status:            signal.Active,
				CanEdit:           true,
				Receivers:         []string{"receiver"},
				DisabledReceivers: []string{"receiver"},
				ReceiverBadges: []signal.ReceiverBadge{{
					ID:       "receiver",
					Name:     "Slack",
					Kind:     signal.ReceiverWebhook,
					Icon:     "slack",
					Disabled: true,
				}},
			}},
		}
		require.NoError(t, p.templates["dashboard"].ExecuteTemplate(&body, "base", data))
		root := parseRenderedHTML(t, body.String())
		requireElement(t, root, "button", map[string]string{
			"data-receiver-url":     "/echo/api/v1/groups/hq/signals/signal/receivers/receiver",
			"data-receiver-enabled": "false",
			"aria-label":            "Slack · Muted",
		})
	})

	t.Run("permanent ping path copies the full URL", func(t *testing.T) {
		t.Parallel()

		var body bytes.Buffer
		data := dashboardData{
			Page:     "dashboard",
			Prefix:   "/echo",
			PingBase: "https://echo.example.com/echo",
			Theme:    p.catalog[0],
			Signals: []signal.Record{
				{
					ID:     "permanent-id",
					Title:  "Backup",
					Status: "waiting",
				},
			},
		}
		require.NoError(t, p.templates["dashboard"].ExecuteTemplate(&body, "base", data))

		root := parseRenderedHTML(t, body.String())
		requireElement(t, root, "button", map[string]string{
			"type":       "button",
			"data-copy":  "https://echo.example.com/echo/ping/permanent-id",
			"aria-label": "Copy ping URL for Backup",
			"title":      "Copy ping URL",
		})
	})
}

func TestPingAliasForm(t *testing.T) {
	t.Parallel()

	t.Run("enabled sends custom alias", func(t *testing.T) {
		t.Parallel()

		repo, w := submitPingAlias(t, "on", "nightly-backup")

		require.Equal(t, http.StatusSeeOther, w.Code)
		assert.Equal(t, "nightly-backup", repo.record.PingAlias)
	})

	t.Run("disabled ignores submitted alias", func(t *testing.T) {
		t.Parallel()

		repo, w := submitPingAlias(t, "", "nightly-backup")

		require.Equal(t, http.StatusSeeOther, w.Code)
		assert.Empty(t, repo.record.PingAlias)
	})

	t.Run("enabled requires a name", func(t *testing.T) {
		t.Parallel()

		_, w := submitPingAlias(t, "on", " ")

		require.Equal(t, http.StatusBadRequest, w.Code)
		assert.Contains(t, w.Body.String(), "ping_alias")
	})
}

// submitPingAlias exercises the alias settings form and captures its response.
func submitPingAlias(t *testing.T, enabled, name string) (*securityRepo, *httptest.ResponseRecorder) {
	t.Helper()

	repo := &securityRepo{}
	form := url.Values{
		"id":           {"backup"},
		"title":        {"Backup"},
		"every":        {"1m"},
		"grace-period": {"0s"},
		"custom_ping":  {enabled},
		"ping_alias":   {name},
	}
	req := httptest.NewRequest(http.MethodPost, "/signals", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	w := httptest.NewRecorder()
	SaveSignal(repo, &Pages{})(w, req)
	return repo, w
}

// securityRepo captures saved signal credentials and verifies submitted pings.
type securityRepo struct {
	// Repository provides unused repository operations.
	signal.Operations
	// record stores the latest signal submitted by the handler.
	record signal.SaveRequest
}

// SaveSignal captures the submitted digest without retaining the plaintext token.
func (s *securityRepo) SaveSignal(_ context.Context, record signal.SaveRequest) (string, error) {
	s.record = record
	return record.ID, nil
}

// Signal returns the persisted signal's browser slug for editor redirects.
func (s *securityRepo) Signal(_ context.Context, id string) (signal.Record, error) {
	return signal.Record{ID: id, Slug: "backup", Settings: s.record.Settings}, nil
}

// Ping verifies the credential captured by SaveSignal.
func (s *securityRepo) Ping(_ context.Context, _, token string) error {
	if !security.Matches(s.record.PingTokenHash, token) {
		return signal.ErrUnauthorized
	}
	return nil
}

func TestSecureSignal(t *testing.T) {
	t.Parallel()

	t.Run("generates and returns token once", func(t *testing.T) {
		t.Parallel()

		secureSignalFixture(t)
	})

	t.Run("rejects missing token", func(t *testing.T) {
		t.Parallel()

		repo, _ := secureSignalFixture(t)
		checkPing(t, repo, "", 401)
	})

	t.Run("rejects incorrect token", func(t *testing.T) {
		t.Parallel()

		repo, _ := secureSignalFixture(t)
		checkPing(t, repo, "Bearer wrong", 401)
	})

	t.Run("accepts valid token", func(t *testing.T) {
		t.Parallel()

		repo, token := secureSignalFixture(t)
		checkPing(t, repo, "Bearer "+token, 200)
	})
}

// secureSignalFixture prepares a signal repository and credential for reporting tests.
func secureSignalFixture(t *testing.T) (*securityRepo, string) {
	t.Helper()

	repo := &securityRepo{}
	form := url.Values{
		"id":           {"backup"},
		"every":        {"1m"},
		"grace-period": {"0s"},
		"secure":       {"on"},
		"token_action": {"generate"},
	}
	req := httptest.NewRequest(http.MethodPost, "/signals", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	response := httptest.NewRecorder()
	SaveSignal(repo, &Pages{prefix: "/echo"})(response, req)

	require.Equal(t, http.StatusOK, response.Code)
	require.Equal(t, "private, no-store", response.Header().Get("Cache-Control"))

	var result pingTokenResponse
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))

	token := result.PingToken

	require.True(t, security.ValidSecret(token))
	require.Equal(t, "/echo/", result.Redirect)
	require.True(t, repo.record.Secure)
	require.Equal(t, security.Digest(token), repo.record.PingTokenHash)

	return repo, token
}

// checkPing verifies the endpoint response for a signal reporting request.
func checkPing(
	t *testing.T,
	repo *securityRepo,
	header string,
	status int,
) {
	t.Helper()

	req := httptest.NewRequest(http.MethodPost, "/ping/backup", nil)
	req.SetPathValue("id", "backup")
	if header != "" {
		req.Header.Set("Authorization", header)
	}
	w := httptest.NewRecorder()
	ingestionendpoint.Ping(repo, slog.Default())(w, req)

	require.Equal(t, status, w.Code)
	if status == 401 {
		require.Contains(t, w.Header().Get("WWW-Authenticate"), "Bearer")
	}
}

func TestLabelsFromForm(t *testing.T) {
	t.Parallel()

	t.Run("unique rows and empty values", func(t *testing.T) {
		t.Parallel()

		labels, err := labelsFromForm(url.Values{
			"label_key": {
				"service",
				"empty",
				"",
			},
			"label_value": {
				"postgresql",
				"",
				"",
			},
		})
		require.NoError(t, err)
		assert.Equal(t, signal.Labels{"service": "postgresql", "empty": ""}, labels)
	})

	t.Run("duplicate rows", func(t *testing.T) {
		t.Parallel()

		_, err := labelsFromForm(url.Values{
			"label_key":   {"service", "service"},
			"label_value": {"postgresql", "redis"},
		})
		assert.ErrorIs(t, err, signal.ErrInvalid)
	})

	t.Run("incomplete row", func(t *testing.T) {
		t.Parallel()

		_, err := labelsFromForm(url.Values{"label_key": {"service"}})
		assert.ErrorIs(t, err, signal.ErrInvalid)
	})

	t.Run("empty key with value", func(t *testing.T) {
		t.Parallel()

		_, err := labelsFromForm(url.Values{"label_key": {""}, "label_value": {"postgresql"}})
		assert.ErrorIs(t, err, signal.ErrInvalid)
	})
}

func TestScheduleFromFormGrace(t *testing.T) {
	t.Parallel()

	t.Run("empty interval grace", func(t *testing.T) {
		t.Parallel()
		schedule, err := scheduleFromForm(url.Values{"every": {"1h"}, "grace-period": {""}})
		require.NoError(t, err)
		assert.Equal(t, time.Hour, schedule.ExpectedEvery)
		assert.Zero(t, schedule.GracePeriod)
	})

	t.Run("omitted cron grace", func(t *testing.T) {
		t.Parallel()
		schedule, err := scheduleFromForm(url.Values{"schedule": {"cron"}, "cron": {"0 2 * * *"}, "timezone": {"UTC"}})
		require.NoError(t, err)
		assert.Equal(t, "0 2 * * *", schedule.Cron)
		assert.Zero(t, schedule.GracePeriod)
	})

	t.Run("explicit grace", func(t *testing.T) {
		t.Parallel()
		schedule, err := scheduleFromForm(url.Values{"every": {"1h"}, "grace-period": {"1m0s"}})
		require.NoError(t, err)
		assert.Equal(t, time.Minute, schedule.GracePeriod)
	})

	t.Run("explicit zero grace", func(t *testing.T) {
		t.Parallel()
		schedule, err := scheduleFromForm(url.Values{"every": {"1h"}, "grace-period": {"0s"}})
		require.NoError(t, err)
		assert.Zero(t, schedule.GracePeriod)
	})
}

func TestExecutionMonitoringForm(t *testing.T) {
	t.Parallel()

	t.Run("configured execution section remains collapsed", func(t *testing.T) {
		t.Parallel()
		p, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
		require.NoError(t, err)
		var body bytes.Buffer
		data := signalFormData{
			SignalEdit: &signal.Record{
				ID:               "backup",
				Title:            "Backup",
				ExpectedEvery:    time.Hour,
				Limits:           signal.ExecutionLimits{MaxRuntime: time.Minute},
				SuccessSummaries: true,
			},
		}
		require.NoError(t, p.templates["dashboard"].ExecuteTemplate(&body, "signal-editor", data))
		root := parseRenderedHTML(t, body.String())
		checkbox := requireElement(t, root, "input", map[string]string{"name": "success_summaries"})
		assert.True(t, hasAttribute(checkbox, "checked"))
		section := checkbox.Parent
		for section != nil && section.Data != "details" {
			section = section.Parent
		}
		require.NotNil(t, section)
		assert.False(t, hasAttribute(section, "open"))
		requireElement(t, section, "input", map[string]string{"name": "max_runtime", "value": "1m0s"})
	})

	t.Run("summary storage is independent of failure diagnostics", func(t *testing.T) {
		t.Parallel()
		form := url.Values{
			"title":             {"Backup"},
			"schedule":          {"interval"},
			"every":             {"1h"},
			"success_summaries": {"on"},
		}
		record, _, err := signalFromForm("backup", form)
		require.NoError(t, err)
		assert.True(t, record.SuccessSummaries)
		assert.False(t, record.FailureMessages)
	})
}
