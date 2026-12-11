package templates_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"text/template"
	"time"
	"unicode/utf8"

	"github.com/containeroo/echo/internal/notification"
	"github.com/containeroo/echo/internal/signal"
	presets "github.com/containeroo/echo/templates"
	"github.com/containeroo/tmplfuncs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// slackField represents a field rendered by a Slack preset.
type slackField struct {
	// Title is the field heading.
	Title string `json:"title"`
	// Value is the plain-text field value.
	Value string `json:"value"`
	// Short permits side-by-side layout.
	Short bool `json:"short"`
}

// slackAttachment represents the notification attachment rendered by a Slack preset.
type slackAttachment struct {
	// Color is the attachment status color.
	Color string `json:"color"`
	// Title is the visible notification title.
	Title string `json:"title"`
	// TitleLink is the optional signal overview URL.
	TitleLink string `json:"title_link"`
	// Fallback is the plain-text notification summary.
	Fallback string `json:"fallback"`
	// Text describes the failure or recovery.
	Text string `json:"text"`
	// Fields contains the signal metadata.
	Fields []slackField `json:"fields"`
	// MarkdownIn lists fields where Slack interprets markup.
	MarkdownIn []string `json:"mrkdwn_in"`
}

func TestSlackPresets(t *testing.T) {
	t.Parallel()

	t.Run("bot", func(t *testing.T) {
		t.Parallel()

		checkSlackPreset(t, "slack-bot", true)
	})

	t.Run("incoming webhook", func(t *testing.T) {
		t.Parallel()

		checkSlackPreset(t, "slack-webhook", false)
	})
}

// checkSlackPreset verifies production previews and rendering using only generic template functions.
func checkSlackPreset(t *testing.T, id string, channel bool) {
	t.Helper()

	catalog, err := presets.Load(nil)
	require.NoError(t, err)

	var preset presets.Preset
	for _, candidate := range catalog[string(signal.ReceiverWebhook)] {
		if candidate.ID == id {
			preset = candidate
			break
		}
	}

	require.NotEmpty(t, preset.ID)

	vars := preset.Values()
	vars["channel"] = "C0123456789"
	settings := signal.ReceiverSettings{
		Title: preset.Title,
		Body:  preset.Body,
		Vars:  vars,
	}

	title, body, err := notification.Preview(
		signal.ReceiverWebhook,
		settings,
		signal.EventMissing,
		false,
	)
	require.NoError(t, err)
	assert.Equal(t, "Nightly backup: Missing", title)

	missing := decodeSlackAttachment(t, body, channel)

	assert.Equal(t, title, missing.Title)
	assert.Equal(t, title, missing.Fallback)
	assert.Equal(t, "#A30200", missing.Color)
	assert.Equal(t, "https://echo.example.com/groups/example-group/signals/example-signal", missing.TitleLink)
	assert.Equal(t, "Reason: Ping deadline exceeded", missing.Text)
	assert.Contains(t, slackFieldValue(missing, "Description"), "Daily database backup")
	assert.Contains(t, slackFieldValue(missing, "Labels"), "environment=production")
	assert.Contains(t, slackFieldValue(missing, "Schedule"), "Every")
	assert.NotEmpty(t, slackFieldValue(missing, "Expected ping"))

	title, body, err = notification.Preview(
		signal.ReceiverWebhook,
		settings,
		signal.EventRestored,
		false,
	)
	require.NoError(t, err)
	assert.Equal(t, "Nightly backup: Restored", title)

	restored := decodeSlackAttachment(t, body, channel)

	assert.Equal(t, "#2EB67D", restored.Color)
	assert.Contains(t, restored.Text, "Downtime lasted")
	assert.NotEmpty(t, slackFieldValue(restored, "Next expected ping"))

	vars["title_prefix"] = "[OPS]"
	vars["status_label_restored"] = "Recovered"
	title, body, err = notification.Preview(
		signal.ReceiverWebhook,
		settings,
		signal.EventRestored,
		true,
	)
	require.NoError(t, err)
	assert.Equal(t, "[TEST] [OPS] Nightly backup: Recovered", title)
	assert.Equal(t, "#D97706", decodeSlackAttachment(t, body, channel).Color)

	funcs := tmplfuncs.FuncMap()
	funcs["formatDuration"] = tmplfuncs.DurationValue
	tmpl, err := template.New("body").Funcs(funcs).Option("missingkey=zero").Parse(preset.Body)
	require.NoError(t, err)

	event := signal.Event{
		Kind:        signal.EventMissing,
		Title:       `Cleanup | <!here> & "quotes"`,
		GroupName:   "hq",
		Cron:        "0 3 * * 6",
		Timezone:    "Europe/Zurich",
		GracePeriod: time.Minute,
		Reason:      "Explicit failure report",
	}
	data := struct {
		// Event supplies the notification context used by the template.
		signal.Event
		// Status supplies the template's display state.
		Status string
		// Vars supplies the receiver's template variables.
		Vars map[string]string
	}{
		Event:  event,
		Status: string(event.Kind),
		Vars:   vars,
	}
	var rendered bytes.Buffer
	require.NoError(t, tmpl.Execute(&rendered, data))

	cron := decodeSlackAttachment(t, rendered.String(), channel)

	assert.Equal(t, event.Title, cron.Title)
	assert.Empty(t, cron.TitleLink)
	assert.Equal(t, "Reason: Explicit failure report", cron.Text)
	assert.Equal(t, "0 3 * * 6", slackFieldValue(cron, "Schedule"))
	assert.Equal(t, "Europe/Zurich", slackFieldValue(cron, "Time zone"))
	assert.Equal(t, "Not recorded", slackFieldValue(cron, "Last successful ping"))
	assert.Empty(t, slackFieldValue(cron, "Description"))
	assert.Empty(t, slackFieldValue(cron, "Labels"))
	assert.Empty(t, slackFieldValue(cron, "Expected ping"))

	data.Labels = signal.Labels{"z": strings.Repeat("🌍", 2000), "a": "<!here>"}
	data.Description = `Literal <!here> & "quotes"`
	rendered.Reset()
	require.NoError(t, tmpl.Execute(&rendered, data))

	literal := decodeSlackAttachment(t, rendered.String(), channel)

	assert.Equal(t, data.Description, slackFieldValue(literal, "Description"))

	labels := slackFieldValue(literal, "Labels")

	assert.True(t, strings.HasPrefix(labels, "a=<!here>\nz="))
	assert.True(t, utf8.ValidString(labels))
	assert.LessOrEqual(t, utf8.RuneCountInString(labels), 1800)
}

// decodeSlackAttachment checks the attachment envelope and confirms markup is disabled.
func decodeSlackAttachment(t *testing.T, body string, channel bool) slackAttachment {
	t.Helper()

	var data struct {
		// Channel captures the Slack channel override.
		Channel *string `json:"channel"`
		// UnfurlLinks captures the requested Slack link preview setting.
		UnfurlLinks *bool `json:"unfurl_links"`
		// UnfurlMedia captures the requested Slack media preview setting.
		UnfurlMedia *bool `json:"unfurl_media"`
		// Attachments contains the rendered Slack message attachments.
		Attachments []slackAttachment `json:"attachments"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &data))
	require.NotNil(t, data.UnfurlLinks)
	require.NotNil(t, data.UnfurlMedia)
	assert.False(t, *data.UnfurlLinks)
	assert.False(t, *data.UnfurlMedia)
	if channel {
		require.NotNil(t, data.Channel)
		assert.Equal(t, "C0123456789", *data.Channel)
	} else {
		assert.Nil(t, data.Channel)
	}

	require.Len(t, data.Attachments, 1)

	attachment := data.Attachments[0]

	assert.Empty(t, attachment.MarkdownIn)
	return attachment
}

// slackFieldValue returns the plain-text value of a named attachment field.
func slackFieldValue(attachment slackAttachment, title string) string {
	for _, field := range attachment.Fields {
		if field.Title == title {
			return field.Value
		}
	}
	return ""
}
