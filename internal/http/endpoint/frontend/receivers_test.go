package frontend

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReceiverEditForm(t *testing.T) {
	t.Parallel()

	p, err := NewPages(testPagesConfig(t, "/hb", slog.Default(), ""))
	require.NoError(t, err)

	t.Run("webhook settings", func(t *testing.T) {
		t.Parallel()

		var body bytes.Buffer
		data := receiversData{
			Prefix:   "/hb",
			CanWrite: true,
			ReceiverEdit: &signal.Receiver{
				ID:   "ops",
				Kind: "webhook",
				Settings: signal.ReceiverSettings{
					URL:        "https://example.org",
					Method:     "PUT",
					SigningKey: "custom-signing-key-0123456789abcdef",
					Headers: map[string]string{
						"Authorization": "Bearer <secret>",
					},
					Body: "custom body",
				},
			},
		}
		renderErr := p.templates["receivers"].ExecuteTemplate(&body, "content", data)
		require.NoError(t, renderErr)

		root := parseRenderedHTML(t, body.String())
		editor := requireElement(
			t,
			root,
			"dialog",
			map[string]string{"id": "receiver-editor"},
		)

		assert.True(t, hasAttribute(editor, "data-open-on-load"))

		form := requireElement(
			t,
			editor,
			"form",
			map[string]string{"data-kind": "webhook"},
		)
		requireElement(t, form, "input", map[string]string{"name": "id", "value": "ops"})
		headers := requireElement(
			t,
			form,
			"div",
			map[string]string{"data-header-rows": ""},
		)
		requireElement(
			t,
			headers,
			"input",
			map[string]string{"name": "header_name", "value": "Authorization"},
		)
		requireElement(
			t,
			headers,
			"input",
			map[string]string{
				"name":  "header_value",
				"type":  "text",
				"value": "Bearer <secret>",
			},
		)

		assert.Contains(t, body.String(), `Bearer &lt;secret&gt;`)
		assert.NotContains(t, body.String(), `<summary>HTTP headers</summary>`)
		assert.Contains(t, body.String(), `custom body`)

		method := requireElement(t, form, "select", map[string]string{"name": "method"})
		put := requireElement(t, method, "option", map[string]string{"value": "PUT"})

		assert.True(t, hasAttribute(put, "selected"))

		requireElement(
			t,
			form,
			"input",
			map[string]string{
				"data-existing-secret": "",
				"value":                "custom-signing-key-0123456789abcdef",
			},
		)
		requireElement(
			t,
			form,
			"input",
			map[string]string{"data-signing-action": "", "value": "keep"},
		)
		add := requireElement(
			t,
			form,
			"button",
			map[string]string{"data-add-signing-key": ""},
		)

		assert.True(t, hasAttribute(add, "hidden"))

		requireElement(
			t,
			form,
			"button",
			map[string]string{"data-regenerate-signing-key": ""},
		)
		requireElement(
			t,
			form,
			"button",
			map[string]string{"data-remove-signing-key": ""},
		)
	})

	t.Run("new webhook defaults to disabled signing", func(t *testing.T) {
		t.Parallel()

		var body bytes.Buffer
		renderErr := p.templates["receivers"].ExecuteTemplate(&body, "content", receiversData{
			CanWrite: true,
		})
		require.NoError(t, renderErr)

		root := parseRenderedHTML(t, body.String())
		form := requireElement(t, root, "form", map[string]string{"data-kind": "webhook"})
		requireElement(
			t,
			form,
			"input",
			map[string]string{"data-signing-action": "", "value": "disabled"},
		)
		add := requireElement(
			t,
			form,
			"button",
			map[string]string{"data-add-signing-key": ""},
		)

		assert.False(t, hasAttribute(add, "hidden"))

		options := requireElement(
			t,
			form,
			"div",
			map[string]string{"data-signing-options": ""},
		)

		assert.True(t, hasAttribute(options, "hidden"))

		actual := findElement(form, "input", map[string]string{"data-existing-secret": ""})
		assert.Nil(t, actual)
	})

	t.Run("email settings", func(t *testing.T) {
		t.Parallel()

		var body bytes.Buffer
		data := receiversData{
			CanWrite:       true,
			ReturnToDetail: true,
			ReceiverEdit: &signal.Receiver{
				ID:   "mail",
				Kind: "email",
				Settings: signal.ReceiverSettings{
					From:     "backup@example.org",
					Host:     "smtp.example.org",
					Port:     465,
					TLS:      "implicit",
					Password: "secret",
					To:       []string{"a@example.org", "b@example.org"},
				},
			},
		}
		renderErr := p.templates["receivers"].ExecuteTemplate(&body, "content", data)
		require.NoError(t, renderErr)

		root := parseRenderedHTML(t, body.String())
		form := requireElement(t, root, "form", map[string]string{"data-kind": "email"})
		requireElement(t, form, "input", map[string]string{"name": "return_to", "value": "detail"})
		requireElement(t, form, "input", map[string]string{"name": "from", "value": "backup@example.org"})
		assert.Equal(t, 1, strings.Count(body.String(), `name="from"`))
		kind := requireElement(
			t,
			form,
			"select",
			map[string]string{"data-receiver-kind": ""},
		)
		selected := hasAttribute(
			requireElement(
				t,
				kind,
				"option",
				map[string]string{"value": "email"},
			),
			"selected",
		)
		assert.True(t, selected)

		tls := requireElement(t, form, "select", map[string]string{"name": "tls"})
		selected2 := hasAttribute(
			requireElement(
				t,
				tls,
				"option",
				map[string]string{"value": "implicit"},
			),
			"selected",
		)
		assert.True(t, selected2)

		requireElement(
			t,
			form,
			"input",
			map[string]string{"name": "port", "value": "465"},
		)
		requireElement(
			t,
			form,
			"input",
			map[string]string{
				"name":  "to",
				"value": "a@example.org, b@example.org",
			},
		)
	})
}

func TestReceiverPreferenceEditor(t *testing.T) {
	t.Parallel()

	p, err := NewPages(testPagesConfig(t, "", slog.Default(), ""))
	require.NoError(t, err)

	t.Run("new receiver defaults to both events", func(t *testing.T) {
		t.Parallel()

		var body bytes.Buffer
		renderErr := p.templates["receivers"].ExecuteTemplate(&body, "content", receiversData{
			CanWrite: true,
		})
		require.NoError(t, renderErr)

		root := parseRenderedHTML(t, body.String())
		form := requireElement(t, root, "form", map[string]string{"data-kind": "webhook"})
		notify := requireElement(
			t,
			form,
			"select",
			map[string]string{"name": "notify_on"},
		)
		selected := hasAttribute(
			requireElement(
				t,
				notify,
				"option",
				map[string]string{"value": "both"},
			),
			"selected",
		)
		assert.True(t, selected)

		requireElement(t, form, "button", map[string]string{"data-icon-choice": "slack"})
	})

	t.Run("edit restores preferences and selected icon", func(t *testing.T) {
		t.Parallel()

		var body bytes.Buffer
		data := receiversData{
			CanWrite: true,
			ReceiverEdit: &signal.Receiver{
				ID:           "ops",
				Kind:         "webhook",
				Icon:         "slack",
				SkipRestored: true,
			},
		}
		renderErr := p.templates["receivers"].ExecuteTemplate(&body, "content", data)
		require.NoError(t, renderErr)

		root := parseRenderedHTML(t, body.String())
		form := requireElement(t, root, "form", map[string]string{"data-kind": "webhook"})
		requireElement(
			t,
			form,
			"input",
			map[string]string{"name": "icon", "value": "slack"},
		)
		notify := requireElement(
			t,
			form,
			"select",
			map[string]string{"name": "notify_on"},
		)
		selected := hasAttribute(
			requireElement(
				t,
				notify,
				"option",
				map[string]string{"value": "missing"},
			),
			"selected",
		)
		assert.True(t, selected)

		selected2 := hasAttribute(
			requireElement(
				t,
				notify,
				"option",
				map[string]string{"value": "restored"},
			),
			"selected",
		)
		assert.False(t, selected2)

		requireElement(
			t,
			form,
			"button",
			map[string]string{
				"data-icon-choice": "slack",
				"data-icon-name":   "Slack",
				"aria-pressed":     "true",
			},
		)
	})
}

// preferenceRepository captures receiver saves without involving PostgreSQL.
type preferenceRepository struct {
	// Repository supplies the unused parts of the persistence interface.
	signal.Operations
	// saved contains the submitted receiver, if the request was valid.
	saved *signal.Receiver
}

func (r *preferenceRepository) SaveReceiver(_ context.Context, receiver signal.Receiver) (string, error) {
	r.saved = &receiver
	return receiver.ID, nil
}

// submitReceiverPreferences submits an isolated URL-encoded receiver form.
func submitReceiverPreferences(t *testing.T, form url.Values) (*preferenceRepository, *httptest.ResponseRecorder) {
	t.Helper()
	repo := &preferenceRepository{}
	form.Set("kind", "webhook")
	form.Set("name", "Ops")
	form.Set("url", "https://example.org")
	req := httptest.NewRequest(http.MethodPost, "/receivers", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	w := httptest.NewRecorder()
	SaveReceiver(repo, &Pages{icons: testIconCatalog(t)})(w, req)
	return repo, w
}

func TestSaveReceiverPreferences(t *testing.T) {
	t.Parallel()

	t.Run("both events and selected icon", func(t *testing.T) {
		t.Parallel()

		repo, w := submitReceiverPreferences(t, url.Values{"notify_on": {"both"}, "icon": {"slack"}})

		require.Equal(t, http.StatusSeeOther, w.Code)
		require.NotNil(t, repo.saved)
		assert.Equal(t, "slack", repo.saved.Icon)
		assert.False(t, repo.saved.SkipMissing)
		assert.False(t, repo.saved.SkipRestored)
	})

	t.Run("restored only", func(t *testing.T) {
		t.Parallel()

		repo, w := submitReceiverPreferences(t, url.Values{"notify_on": {"restored"}})

		require.Equal(t, http.StatusSeeOther, w.Code)
		require.NotNil(t, repo.saved)
		assert.True(t, repo.saved.SkipMissing)
		assert.False(t, repo.saved.SkipRestored)
	})

	t.Run("missing only", func(t *testing.T) {
		t.Parallel()

		repo, w := submitReceiverPreferences(t, url.Values{"notify_on": {"missing"}})

		require.Equal(t, http.StatusSeeOther, w.Code)
		require.NotNil(t, repo.saved)
		assert.False(t, repo.saved.SkipMissing)
		assert.True(t, repo.saved.SkipRestored)
	})

	t.Run("rejects unknown event mode", func(t *testing.T) {
		t.Parallel()

		repo, w := submitReceiverPreferences(t, url.Values{"notify_on": {"none"}})

		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Nil(t, repo.saved)
	})

	t.Run("rejects neither event", func(t *testing.T) {
		t.Parallel()

		repo, w := submitReceiverPreferences(t, url.Values{})

		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Contains(t, w.Body.String(), "notify_on")
		assert.Nil(t, repo.saved)
	})

	t.Run("rejects arbitrary icon", func(t *testing.T) {
		t.Parallel()

		repo, w := submitReceiverPreferences(t, url.Values{
			"notify_on": {"missing"},
			"icon":      {"<svg onload=alert(1)>"},
		})

		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Contains(t, w.Body.String(), "icon")
		assert.Nil(t, repo.saved)
	})
}

func TestHeaderFields(t *testing.T) {
	t.Parallel()

	t.Run("normalizes names and ignores blank rows", func(t *testing.T) {
		t.Parallel()

		headers, err := headerFields([]string{"authorization", ""}, []string{"Bearer secret", ""})
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"Authorization": "Bearer secret"}, headers)
	})

	t.Run("rejects case-insensitive duplicates", func(t *testing.T) {
		t.Parallel()

		_, err := headerFields([]string{"X-Test", "x-test"}, []string{"1", "2"})
		require.Error(t, err)
	})

	t.Run("rejects value without header name", func(t *testing.T) {
		t.Parallel()

		_, err := headerFields([]string{""}, []string{"value"})
		require.Error(t, err)
	})

	t.Run("rejects incomplete row", func(t *testing.T) {
		t.Parallel()

		_, err := headerFields([]string{"X-Test"}, []string{"1", "2"})
		require.Error(t, err)
	})
}

func TestReceiverSecretForm(t *testing.T) {
	t.Parallel()

	t.Run("receiver editor displays only stored references", func(t *testing.T) {
		t.Parallel()

		p, err := NewPages(testPagesConfig(t, "/echo", slog.Default(), ""))
		require.NoError(t, err)

		var body bytes.Buffer
		data := receiversData{
			CanWrite: true,
			Secrets: []secret.Entry{
				{
					Name:   "slack-token",
					Source: secret.Encrypted,
				},
			},
			ReceiverEdit: &signal.Receiver{
				ID:   "receiver",
				Kind: "webhook",
				Settings: signal.ReceiverSettings{
					URL: "https://example.org",
					Headers: map[string]string{
						"Authorization": "Bearer ${slack-token}",
					},
				},
			},
		}
		renderErr := p.templates["receivers"].ExecuteTemplate(&body, "content", data)
		require.NoError(t, renderErr)
		assert.Contains(t, body.String(), `value="Bearer ${slack-token}"`)
		assert.Contains(t, body.String(), `data-secret-name="slack-token"`)
		assert.Contains(t, body.String(), `data-secret-input`)
		assert.NotContains(t, body.String(), `data-secret-picker`)
		assert.NotContains(t, body.String(), `Insert secret…</option>`)
		assert.Contains(t, body.String(), `id="secret-catalog"`)
		assert.Contains(t, body.String(), `data-secret-source="encrypted"`)
	})
}

func TestReceiverTestHandler(t *testing.T) {
	t.Parallel()

	t.Run("returns no content on successful delivery", func(t *testing.T) {
		t.Parallel()

		w := submitReceiverTest(func(_ context.Context, id string, event signal.EventKind) error {
			assert.Equal(t, signal.EventRestored, event)
			assert.Equal(t, "ops", id)
			return nil
		})

		assert.Equal(t, http.StatusNoContent, w.Code)
		assert.Empty(t, w.Body.String())
		assert.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
	})

	t.Run("rejects forbidden receivers", func(t *testing.T) {
		t.Parallel()

		w := submitReceiverTest(func(context.Context, string, signal.EventKind) error {
			return group.ErrForbidden
		})

		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("reports missing receivers", func(t *testing.T) {
		t.Parallel()

		w := submitReceiverTest(func(context.Context, string, signal.EventKind) error {
			return signal.ErrUnknown
		})

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("reports safe HTTP response status", func(t *testing.T) {
		t.Parallel()

		w := submitReceiverTest(func(context.Context, string, signal.EventKind) error {
			return &signal.TestDeliveryError{StatusCode: 200}
		})

		assert.Equal(t, http.StatusBadGateway, w.Code)
		assert.Contains(t, w.Body.String(), "HTTP 200")
	})

	t.Run("reports the configured response error code", func(t *testing.T) {
		t.Parallel()

		w := submitReceiverTest(func(context.Context, string, signal.EventKind) error {
			return &signal.TestDeliveryError{
				StatusCode:       http.StatusOK,
				ResponseRejected: true,
				ErrorCode:        "channel_not_found",
			}
		})

		assert.Equal(t, http.StatusBadGateway, w.Code)
		assert.Contains(t, w.Body.String(), "Response validation failed (HTTP 200): channel_not_found")
	})

	t.Run("reports missing secrets safely", func(t *testing.T) {
		t.Parallel()

		w := submitReceiverTest(func(context.Context, string, signal.EventKind) error {
			return secret.ErrUnavailable
		})

		assert.Equal(t, http.StatusBadGateway, w.Code)
		assert.Contains(t, w.Body.String(), "A receiver secret is unavailable")
	})

	t.Run("does not expose destination errors", func(t *testing.T) {
		t.Parallel()

		w := submitReceiverTest(func(context.Context, string, signal.EventKind) error {
			return fmt.Errorf("private-token: %w", signal.ErrTestDelivery)
		})

		assert.Equal(t, http.StatusBadGateway, w.Code)
		assert.NotContains(t, w.Body.String(), "private-token")
		assert.Contains(t, w.Body.String(), "Test notification failed")
	})
}

// submitReceiverTest exercises the receiver test endpoint with the supplied delivery callback.
func submitReceiverTest(test func(context.Context, string, signal.EventKind) error) *httptest.ResponseRecorder {
	req := httptest.NewRequest(
		http.MethodPost,
		"/groups/group/receivers/ops/test",
		strings.NewReader("event=restored"),
	)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetPathValue("id", "ops")
	req.Header.Set("Accept", "application/json")
	w := httptest.NewRecorder()
	TestReceiver(test, &Pages{})(w, req)
	return w
}

func TestReceiverTestButton(t *testing.T) {
	t.Parallel()

	p, err := NewPages(testPagesConfig(t, "/hb", slog.Default(), ""))
	require.NoError(t, err)

	t.Run("only editable receivers have a test button", func(t *testing.T) {
		t.Parallel()

		var body bytes.Buffer
		data := receiversData{
			Prefix:    "/hb",
			ScopePath: "/groups/group",
			Receivers: []signal.ReceiverMetadata{
				{
					ID:      "ops",
					GroupID: "group",
					Name:    "Operations",
					Kind:    "webhook",
					CanEdit: true,
				},
				{
					ID:   "global",
					Name: "Global",
					Kind: "email",
				},
				{
					ID:      "readonly",
					GroupID: "group",
					Name:    "Read only",
					Kind:    "email",
				},
			},
		}
		renderErr := p.templates["receivers"].ExecuteTemplate(&body, "content", data)
		require.NoError(t, renderErr)
		assert.Contains(t, body.String(), `data-test-receiver="/hb/groups/group/receivers/ops/test"`)
		assert.NotContains(t, body.String(), `/receivers/global/test`)
		assert.NotContains(t, body.String(), `/receivers/readonly/test`)
	})
}

func TestReceiverEditorTestButton(t *testing.T) {
	t.Parallel()

	p, err := NewPages(testPagesConfig(t, "/hb", slog.Default(), ""))
	require.NoError(t, err)

	t.Run("group webhook editor", func(t *testing.T) {
		t.Parallel()

		var body bytes.Buffer
		data := receiversData{
			Prefix:    "/hb",
			ScopePath: "/groups/group",
			CanWrite:  true,
			ReceiverEdit: &signal.Receiver{
				ID:   "ops",
				Name: "Slack",
				Kind: "webhook",
			},
		}
		require.NoError(t, p.templates["receivers"].ExecuteTemplate(&body, "content", data))
		root := parseRenderedHTML(t, body.String())
		form := requireElement(t, root, "form", map[string]string{"data-kind": "webhook"})
		requireElement(t, form, "button", map[string]string{"type": "button", "data-test-receiver": "/hb/groups/group/receivers/ops/test"})
	})

	t.Run("global email editor", func(t *testing.T) {
		t.Parallel()

		var body bytes.Buffer
		data := receiversData{
			Prefix:    "/hb",
			ScopePath: "/admin",
			CanWrite:  true,
			ReceiverEdit: &signal.Receiver{
				ID:   "mail",
				Name: "Mail",
				Kind: "email",
			},
		}
		require.NoError(t, p.templates["receivers"].ExecuteTemplate(&body, "content", data))
		root := parseRenderedHTML(t, body.String())
		form := requireElement(t, root, "form", map[string]string{"data-kind": "email"})
		requireElement(t, form, "button", map[string]string{"type": "button", "data-test-receiver": "/hb/admin/receivers/mail/test"})
	})

	t.Run("new receiver has no test button", func(t *testing.T) {
		t.Parallel()

		var body bytes.Buffer
		require.NoError(t, p.templates["receivers"].ExecuteTemplate(&body, "content", receiversData{CanWrite: true}))
		assert.NotContains(t, body.String(), "data-test-receiver=")
	})
}

func TestReceiverSettings(t *testing.T) {
	t.Parallel()

	t.Run("preserves variables and typed JSON matcher", func(t *testing.T) {
		t.Parallel()

		cfg, err := receiverSettings(
			"webhook",
			url.Values{
				"title":                  {"{{ .SignalTitle }}"},
				"var_name":               {"channel"},
				"var_value":              {"C123"},
				"response_mode":          {"json"},
				"response_pointer":       {"/ok"},
				"response_equals":        {"true"},
				"response_error_pointer": {"/error"},
			},
		)
		require.NoError(t, err)
		assert.Equal(t, "C123", cfg.Vars["channel"])
		require.NotNil(t, cfg.Response.JSON)
		assert.JSONEq(t, `true`, string(cfg.Response.JSON.Equals))
		require.NoError(t, cfg.Response.Rule().Evaluate(200, []byte(`{"ok":true}`)))
	})

	t.Run("preserves copied metadata independently of the catalog", func(t *testing.T) {
		t.Parallel()

		cfg, err := receiverSettings("webhook", url.Values{
			"preset":          {"removed-preset"},
			"preset_metadata": {`{"name":"Removed preset","vars":{"color":{"label":"Accent","type":"color","order":10}}}`},
			"var_name":        {"color", "environment"},
			"var_value":       {"#A30200", "production"},
		})
		require.NoError(t, err)
		require.NotNil(t, cfg.PresetMetadata)
		assert.Equal(t, "Removed preset", cfg.PresetMetadata.Name)
		assert.Equal(t, signal.VariableColor, cfg.PresetMetadata.Vars["color"].Type)
		assert.Equal(t, "production", cfg.Vars["environment"])
	})

	t.Run("parses SMTP fields and trims recipients", func(t *testing.T) {
		t.Parallel()

		cfg, err := receiverSettings(signal.ReceiverEmail, url.Values{
			"title":    {"Notification"},
			"body":     {"Message"},
			"host":     {"smtp.example.org"},
			"port":     {"587"},
			"from":     {"echo@example.org"},
			"to":       {"one@example.org, two@example.org "},
			"user":     {"echo"},
			"password": {"fixture-password"},
			"tls":      {"starttls"},
		})
		require.NoError(t, err)
		assert.Equal(t, "Notification", cfg.Title)
		assert.Equal(t, "Message", cfg.Body)
		assert.Equal(t, "smtp.example.org", cfg.Host)
		assert.Equal(t, 587, cfg.Port)
		assert.Equal(t, "echo@example.org", cfg.From)
		assert.Equal(t, []string{"one@example.org", "two@example.org"}, cfg.To)
		assert.Equal(t, "echo", cfg.User)
		assert.Equal(t, "fixture-password", cfg.Password)
		assert.Equal(t, "starttls", cfg.TLS)
	})

	t.Run("rejects nonnumeric SMTP port", func(t *testing.T) {
		t.Parallel()

		_, err := receiverSettings(signal.ReceiverEmail, url.Values{"port": {"invalid"}})
		require.ErrorIs(t, err, signal.ErrInvalid)
	})

	t.Run("rejects malformed schema", func(t *testing.T) {
		t.Parallel()

		_, err := receiverSettings(
			"webhook",
			url.Values{
				"preset_metadata": {`{"vars":{"channel":{"type":"unknown"}}}`},
			},
		)
		require.ErrorIs(t, err, signal.ErrInvalid)
	})

	t.Run("rejects duplicate variables", func(t *testing.T) {
		t.Parallel()

		_, err := receiverSettings(
			"webhook",
			url.Values{
				"var_name":  {"channel", "channel"},
				"var_value": {"one", "two"},
			},
		)
		require.ErrorIs(t, err, signal.ErrInvalid)
	})

	t.Run("rejects invalid JSON", func(t *testing.T) {
		t.Parallel()

		_, err := receiverSettings(
			"webhook",
			url.Values{
				"response_mode":   {"json"},
				"response_equals": {"not-json"},
			},
		)
		require.ErrorIs(t, err, signal.ErrInvalid)
	})
}

func TestReceiverPreview(t *testing.T) {
	t.Parallel()

	t.Run("simulates a test notification", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodPost, "/receivers/preview", strings.NewReader(`{"kind":"webhook","title":"Demo","body":"{{ .Test }}","event":"missing","test":true}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		ReceiverPreview(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), `"body":"true"`)
	})

	t.Run("renders unsaved templates", func(t *testing.T) {
		t.Parallel()

		req := httptest.NewRequest(
			http.MethodPost,
			"/receivers/preview",
			strings.NewReader(`{"kind":"webhook","title":"{{ .Vars.name }}","body":"{{ .Title }}","vars":{"name":"Demo"},"event":"restored"}`),
		)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		ReceiverPreview(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		assert.JSONEq(t, `{"title":"Demo","body":"Demo"}`, w.Body.String())
	})

	t.Run("renders synthetic variable secrets without a repository", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodPost, "/receivers/preview", strings.NewReader(`{"kind":"webhook","title":"{{ .Vars.token }}","body":"{{ .Vars.count }}","vars":{"token":"Bearer ${token}","count":"${number}"},"preset_metadata":{"vars":{"count":{"type":"number"}}},"event":"restored"}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		ReceiverPreview(w, req)
		require.Equal(t, http.StatusOK, w.Code)
		assert.JSONEq(t, `{"title":"Bearer secret-value","body":"1"}`, w.Body.String())
	})

	t.Run("rejects unknown input fields", func(t *testing.T) {
		t.Parallel()

		req := httptest.NewRequest(
			http.MethodPost,
			"/receivers/preview",
			strings.NewReader(`{"kind":"webhook","url":"https://example.org"}`),
		)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		ReceiverPreview(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func TestResponseStatusCodes(t *testing.T) {
	t.Parallel()

	t.Run("empty", func(t *testing.T) {
		t.Parallel()

		codes, err := responseStatusCodes("  ")
		require.NoError(t, err)
		assert.Nil(t, codes)
	})

	t.Run("valid codes", func(t *testing.T) {
		t.Parallel()

		codes, err := responseStatusCodes("100, 200, 599")
		require.NoError(t, err)
		assert.Equal(t, []int{100, 200, 599}, codes)
	})

	t.Run("invalid code", func(t *testing.T) {
		t.Parallel()

		codes, err := responseStatusCodes("200, 600")
		var fieldErr *signal.FieldError
		require.ErrorAs(t, err, &fieldErr)
		assert.Equal(t, "response_codes", fieldErr.Field)
		assert.Nil(t, codes)
	})

	t.Run("invalid number", func(t *testing.T) {
		t.Parallel()

		_, err := responseStatusCodes("200, invalid")
		var fieldErr *signal.FieldError
		require.ErrorAs(t, err, &fieldErr)
		assert.Equal(t, "response_codes", fieldErr.Field)
	})
}

func TestResponseTextFields(t *testing.T) {
	t.Parallel()

	t.Run("equals empty string", func(t *testing.T) {
		t.Parallel()

		form := url.Values{"response_operator": {"equals"}}

		matcher, err := responseTextFields(form)
		require.NoError(t, err)
		require.NotNil(t, matcher)
		require.NotNil(t, matcher.Equals)
		assert.Empty(t, *matcher.Equals)
		assert.Nil(t, matcher.Contains)
	})

	t.Run("contains", func(t *testing.T) {
		t.Parallel()

		form := url.Values{
			"response_operator": {"contains"},
			"response_text":     {"ok"},
		}

		matcher, err := responseTextFields(form)
		require.NoError(t, err)
		require.NotNil(t, matcher)
		require.NotNil(t, matcher.Contains)
		assert.Equal(t, "ok", *matcher.Contains)
		assert.Nil(t, matcher.Equals)
	})

	t.Run("unknown operator", func(t *testing.T) {
		t.Parallel()

		matcher, err := responseTextFields(url.Values{})
		var fieldErr *signal.FieldError
		require.ErrorAs(t, err, &fieldErr)
		assert.Equal(t, "response_operator", fieldErr.Field)
		assert.Nil(t, matcher)
	})
}

func TestResponseJSONFields(t *testing.T) {
	t.Parallel()

	t.Run("typed value and pointers", func(t *testing.T) {
		t.Parallel()

		form := url.Values{
			"response_pointer":       {"/ok"},
			"response_equals":        {"true"},
			"response_error_pointer": {"/error"},
		}

		matcher, err := responseJSONFields(form)
		require.NoError(t, err)
		require.NotNil(t, matcher)
		assert.Equal(t, "/ok", matcher.Pointer)
		assert.Equal(t, json.RawMessage("true"), matcher.Equals)
		assert.Equal(t, "/error", matcher.ErrorPointer)
	})

	t.Run("invalid JSON", func(t *testing.T) {
		t.Parallel()

		form := url.Values{"response_equals": {"invalid"}}

		matcher, err := responseJSONFields(form)
		var fieldErr *signal.FieldError
		require.ErrorAs(t, err, &fieldErr)
		assert.Equal(t, "response_equals", fieldErr.Field)
		assert.Nil(t, matcher)
	})
}

func TestResponseFields(t *testing.T) {
	t.Parallel()

	t.Run("default matcher", func(t *testing.T) {
		t.Parallel()

		rule, err := responseFields(url.Values{})
		require.NoError(t, err)
		assert.Equal(t, signal.ResponseRule{}, rule)
	})

	t.Run("status codes and JSON matcher", func(t *testing.T) {
		t.Parallel()

		form := url.Values{
			"response_codes":   {"200, 202"},
			"response_mode":    {"json"},
			"response_pointer": {"/ok"},
			"response_equals":  {"true"},
		}

		rule, err := responseFields(form)
		require.NoError(t, err)
		require.NotNil(t, rule.JSON)
		assert.Equal(t, []int{200, 202}, rule.StatusCodes)
		assert.Equal(t, "/ok", rule.JSON.Pointer)
		assert.Equal(t, json.RawMessage("true"), rule.JSON.Equals)
		assert.Nil(t, rule.Text)
	})

	t.Run("unknown mode", func(t *testing.T) {
		t.Parallel()

		form := url.Values{"response_mode": {"unknown"}}

		_, err := responseFields(form)
		var fieldErr *signal.FieldError
		require.ErrorAs(t, err, &fieldErr)
		assert.Equal(t, "response_mode", fieldErr.Field)
	})

	t.Run("status code errors take precedence", func(t *testing.T) {
		t.Parallel()

		form := url.Values{
			"response_codes": {"invalid"},
			"response_mode":  {"unknown"},
		}

		_, err := responseFields(form)
		var fieldErr *signal.FieldError
		require.ErrorAs(t, err, &fieldErr)
		assert.Equal(t, "response_codes", fieldErr.Field)
	})

	t.Run("invalid final rule", func(t *testing.T) {
		t.Parallel()

		form := url.Values{
			"response_mode":     {"text"},
			"response_operator": {"contains"},
		}

		_, err := responseFields(form)
		var fieldErr *signal.FieldError
		require.ErrorAs(t, err, &fieldErr)
		assert.Equal(t, "response_mode", fieldErr.Field)
	})
}
