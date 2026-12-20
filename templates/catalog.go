// Package templates supplies editable notification presets.
package templates

import (
	"embed"
	"encoding/json"
	"errors"

	"strings"

	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/notifykit/presets"
)

// files contains the bundled preset directories.
//
//go:embed webhook email
var files embed.FS

// WebhookBody is the default webhook payload template.
//
//go:embed webhook/default/body.tmpl
var WebhookBody string

// EmailBody is the default email body template.
//
//go:embed email/default/body.tmpl
var EmailBody string

// Title is the default notification title template.
//
//go:embed webhook/default/title.tmpl
var Title string

// WebhookDefaults provides optional connection and acceptance defaults.
type WebhookDefaults struct {
	// URL is the default destination, if specified.
	URL string `json:"url" yaml:"url"`
	// Method is the HTTP method.
	Method string `json:"method" yaml:"method"`
	// Headers contains optional request headers.
	Headers map[string]string `json:"headers" yaml:"headers"`
	// Response defines webhook success criteria.
	Response signal.ResponseRule `json:"response" yaml:"response"`
}

// EmailDefaults provides optional SMTP connection defaults.
type EmailDefaults struct {
	// Host is the SMTP hostname.
	Host string `json:"host" yaml:"host"`
	// Port is the SMTP port.
	Port int `json:"port" yaml:"port"`
	// TLS selects transport security.
	TLS string `json:"tls" yaml:"tls"`
	// From is the sender address.
	From string `json:"from" yaml:"from"`
	// To lists default recipients.
	To []string `json:"to" yaml:"to"`
}

// Preset contains a complete, copyable receiver template configuration.
type Preset struct {
	// ID is the directory name within a delivery kind.
	ID string `json:"id" yaml:"-"`
	// Name is the human-readable preset name.
	Name string `json:"name" yaml:"name"`
	// Description describes the integration.
	Description string `json:"description" yaml:"description"`
	// Icon selects a bundled receiver logo.
	Icon string `json:"icon" yaml:"icon"`
	// Vars describes configurable template variables.
	Vars map[string]signal.VariableDefinition `json:"vars" yaml:"vars"`
	// Webhook supplies optional webhook connection defaults.
	Webhook *WebhookDefaults `json:"webhook" yaml:"webhook"`
	// Email supplies optional SMTP connection defaults.
	Email *EmailDefaults `json:"email" yaml:"email"`
	// Title is the loaded title template source.
	Title string `json:"title" yaml:"-"`
	// Body is the loaded body template source.
	Body string `json:"body" yaml:"-"`
}

// Values copies the preset's string defaults into a receiver variable map.
func (p Preset) Values() map[string]string {
	values := make(map[string]string, len(p.Vars))
	for name, variable := range p.Vars {
		values[name] = variable.Default
	}
	return values
}

// JSON serializes preset metadata for the escaped HTML picker attribute.
func (p Preset) JSON() (string, error) {
	data, err := json.Marshal(p)
	return string(data), err
}

// Catalog groups named notification presets by delivery kind.
type Catalog map[string][]Preset

// Load overlays complete preset directories in argument order.
func Load(dirs []string) (Catalog, error) {
	sources, err := presets.Sources(files, dirs...)
	if err != nil {
		return nil, err
	}

	catalog := Catalog{}
	for _, kind := range []signal.ReceiverKind{signal.ReceiverWebhook, signal.ReceiverEmail} {
		bundles, err := presets.Load(sources, string(kind), func(bundle presets.Bundle[Preset]) error {
			return validatePreset(kind, bundle)
		})
		if err != nil {
			return nil, err
		}

		for _, bundle := range bundles {
			p := bundle.Metadata
			p.ID, p.Title, p.Body = bundle.ID, bundle.Title, bundle.Body
			catalog[string(kind)] = append(catalog[string(kind)], p)
		}
	}
	return catalog, nil
}

// validatePreset enforces Echo's title, receiver and variable requirements before overlays.
func validatePreset(kind signal.ReceiverKind, bundle presets.Bundle[Preset]) error {
	if bundle.Title == "" {
		return errors.New("title template is required")
	}
	p := bundle.Metadata
	if strings.TrimSpace(p.Name) == "" {
		return errors.New("name is required")
	}
	if !p.matchesConnectionKind(kind) {
		return errors.New("connection defaults do not match preset kind")
	}
	if err := (signal.PresetMetadata{
		Name:        p.Name,
		Description: p.Description,
		Vars:        p.Vars,
	}).Validate(); err != nil {
		return err
	}
	if p.Webhook != nil {
		if err := p.Webhook.Response.Rule().Validate(); err != nil {
			return err
		}
	}
	return nil
}

// matchesConnectionKind rejects connection defaults belonging to another receiver kind.
func (p Preset) matchesConnectionKind(kind signal.ReceiverKind) bool {
	switch kind {
	case signal.ReceiverEmail:
		return p.Webhook == nil
	case signal.ReceiverWebhook:
		return p.Email == nil
	default:
		return true
	}
}
