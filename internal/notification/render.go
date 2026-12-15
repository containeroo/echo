package notification

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"strings"

	"github.com/containeroo/echo/internal/signal"
	presets "github.com/containeroo/echo/templates"
	"github.com/containeroo/notifykit/templates"
)

// titleTemplate renders the configured title before the body and guarantees a test prefix.
func titleTemplate(source string) (*templates.StringTemplate, error) {
	raw, err := templates.ParseStringTemplate("title", cmp.Or(source, presets.Title), notificationFuncs, templates.WithMissingKey(templates.MissingKeyZero))
	if err != nil {
		return nil, err
	}
	return templates.ParseStringTemplate("title-wrapper", "{{ renderTitle . }}", templates.WithFunc("renderTitle", func(data messageData) (string, error) {
		title, err := raw.Render(data)
		if err != nil {
			return "", err
		}

		title = strings.TrimSpace(title)
		if title == "" {
			return "", errors.New("notification title must not be empty")
		}

		if data.Test && !hasTestTitlePrefix(title) {
			title = "[TEST] " + title
		}

		return title, nil
	}))
}

// Preview renders the same title and body as delivery without resolving secrets or sending traffic.
func Preview(kind signal.ReceiverKind, settings signal.ReceiverSettings, event signal.EventKind, test bool) (renderedTitle, renderedBody string, err error) {
	if !event.Notifies() {
		return "", "", signal.InvalidField("event", "Choose Missing or Signal restored.")
	}

	title, err := titleTemplate(settings.Title)
	if err != nil {
		return "", "", signal.InvalidField("title", err.Error())
	}

	sample, err := signal.SampleReceiverSecrets(signal.Receiver{
		Settings: signal.ReceiverSettings{
			Vars:           settings.Vars,
			PresetMetadata: settings.PresetMetadata,
		},
	})
	if err != nil {
		return "", "", err
	}
	data := payload(sample, sampleEvent(event, test))
	renderedTitle, err = title.Render(data.Data(""))
	if err != nil {
		return "", "", signal.InvalidField("title", err.Error())
	}

	body, err := bodyTemplate(kind, settings.Body)
	if err != nil {
		return "", "", signal.InvalidField("body", err.Error())
	}

	rendered, err := body.Render(data.Data(renderedTitle))
	if err != nil {
		return "", "", signal.InvalidField("body", err.Error())
	}

	if len(rendered) > maxPreviewBodyBytes || len(renderedTitle) > maxPreviewTitleBytes {
		return "", "", fmt.Errorf("%w: preview exceeds size limit", signal.ErrInvalid)
	}

	if kind == signal.ReceiverWebhook {
		// Match delivery normalization without trimming whitespace from email bodies.
		rendered = bytes.TrimSpace(rendered)
	}

	return renderedTitle, string(rendered), nil
}

// bodyTemplate parses a receiver body using the same defaults and helpers for previews and delivery.
func bodyTemplate(kind signal.ReceiverKind, source string) (*templates.Template, error) {
	var fallback string
	switch kind {
	case signal.ReceiverWebhook:
		fallback = presets.WebhookBody
	case signal.ReceiverEmail:
		fallback = presets.EmailBody
	default:
		return nil, signal.InvalidField("kind", "Unknown receiver type.")
	}
	return templates.ParseTemplate("body", cmp.Or(source, fallback), notificationFuncs, templates.WithMissingKey(templates.MissingKeyZero))
}

// ValidatePresetTemplates checks template syntax without requiring configured destinations or variables.
func ValidatePresetTemplates(kind signal.ReceiverKind, preset presets.Preset) error {
	if _, err := titleTemplate(preset.Title); err != nil {
		return err
	}
	_, err := bodyTemplate(kind, preset.Body)
	return err
}
