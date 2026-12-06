// Package templates supplies editable notification presets.
package templates

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/containeroo/echo/internal/signal"
	"go.yaml.in/yaml/v3"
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
	sources, err := templateSources(dirs)
	if err != nil {
		return nil, err
	}
	catalog := Catalog{}
	for _, kind := range []signal.ReceiverKind{signal.ReceiverWebhook, signal.ReceiverEmail} {
		byID := map[string]Preset{}
		for _, source := range sources {
			if err := loadDirectory(source, kind, byID); err != nil {
				return nil, err
			}
		}
		for _, preset := range byID {
			catalog[string(kind)] = append(catalog[string(kind)], preset)
		}
		slices.SortFunc(catalog[string(kind)], func(a, b Preset) int { return strings.Compare(a.ID, b.ID) })
	}
	return catalog, nil
}

// templateSources validates deployment directories and keeps their override order.
func templateSources(dirs []string) ([]fs.FS, error) {
	sources := []fs.FS{files}
	for _, dir := range dirs {
		info, err := os.Stat(dir)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("template directory %q is not a directory", dir)
		}
		sources = append(sources, os.DirFS(dir))
	}
	return sources, nil
}

// loadDirectory reads each complete preset in one delivery directory.
func loadDirectory(source fs.FS, kind signal.ReceiverKind, byID map[string]Preset) error {
	entries, err := fs.ReadDir(source, string(kind))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		preset, err := loadPreset(source, kind, entry.Name())
		if err != nil {
			return fmt.Errorf("preset %s/%s: %w", kind, entry.Name(), err)
		}
		byID[preset.ID] = preset
	}
	return nil
}

// loadPreset reads strict YAML and both required template files.
func loadPreset(source fs.FS, kind signal.ReceiverKind, id string) (Preset, error) {
	root := path.Join(string(kind), id)
	data, err := fs.ReadFile(source, path.Join(root, "preset.yaml"))
	if err != nil {
		return Preset{}, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	var p Preset
	if err := decoder.Decode(&p); err != nil {
		return p, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return p, errors.New("expected one YAML document")
	}
	p.ID = id
	if strings.TrimSpace(p.Name) == "" {
		return p, errors.New("name is required")
	}
	if !p.matchesConnectionKind(kind) {
		return p, errors.New("connection defaults do not match preset kind")
	}
	if err := (signal.PresetMetadata{Name: p.Name, Description: p.Description, Vars: p.Vars}).Validate(); err != nil {
		return p, err
	}
	if p.Webhook != nil {
		if err := p.Webhook.Response.Rule().Validate(); err != nil {
			return p, err
		}
	}
	title, err := fs.ReadFile(source, path.Join(root, "title.tmpl"))
	if err != nil {
		return p, err
	}
	body, err := fs.ReadFile(source, path.Join(root, "body.tmpl"))
	if err != nil {
		return p, err
	}
	p.Title, p.Body = string(title), string(body)
	if strings.TrimSpace(p.Title) == "" || strings.TrimSpace(p.Body) == "" {
		return p, errors.New("title and body templates must not be empty")
	}
	return p, nil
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
