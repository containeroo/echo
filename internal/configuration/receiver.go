package configuration

import (
	"errors"
	"io/fs"
	"maps"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/containeroo/echo/internal/signal"
	presets "github.com/containeroo/echo/templates"
	"go.yaml.in/yaml/v4"
)

// maxTemplateBytes bounds one inline or external notification template.
const maxTemplateBytes = 256 * 1024

// receiverDocument holds YAML-only overrides, separate from the resolved receiver model.
type receiverDocument struct {
	// Title overrides the resource's display label.
	Title string `yaml:"title"`
	// Description documents the destination.
	Description string `yaml:"description"`
	// Type selects the delivery adapter.
	Type signal.ReceiverKind `yaml:"type"`
	// Preset identifies an existing catalog entry of the selected type.
	Preset string `yaml:"preset"`
	// Icon overrides the inherited catalog icon.
	Icon *string `yaml:"icon"`
	// SkipMissing suppresses failure and runtime warning notifications.
	SkipMissing bool `yaml:"skip-missing"`
	// SkipRestored suppresses recovery notifications.
	SkipRestored bool `yaml:"skip-restored"`
	// Settings contains explicitly supplied connection overrides.
	Settings connectionOverrides `yaml:"settings"`
	// Templates overrides the inherited title and body independently.
	Templates templateOverrides `yaml:"templates"`
	// Vars merges template variables by key; null removes an inherited key.
	Vars map[string]*string `yaml:"vars"`
}

// connectionOverrides distinguishes omitted settings from explicit zero values.
type connectionOverrides struct {
	// URL overrides the webhook destination.
	URL *string `yaml:"url"`
	// Method overrides the HTTP method.
	Method *string `yaml:"method"`
	// SigningKey overrides the optional webhook signing credential.
	SigningKey *string `yaml:"signing-key"`
	// Headers merges case-insensitive webhook header names.
	Headers map[string]*string `yaml:"headers"`
	// Host overrides the SMTP host.
	Host *string `yaml:"host"`
	// Port overrides the SMTP port.
	Port *int `yaml:"port"`
	// User overrides the SMTP authentication username.
	User *string `yaml:"user"`
	// Password overrides the SMTP authentication credential.
	Password *string `yaml:"password"`
	// From overrides the SMTP sender.
	From *string `yaml:"from"`
	// To replaces the SMTP recipient list.
	To *[]string `yaml:"to"`
	// TLS overrides the SMTP transport security mode.
	TLS *string `yaml:"tls"`
	// Response replaces the entire webhook acceptance rule.
	Response *signal.ResponseRule `yaml:"response"`
}

// templateOverrides selects independent title and body sources.
type templateOverrides struct {
	// Title optionally replaces the subject template.
	Title *templateSource `yaml:"title"`
	// Body optionally replaces the payload template.
	Body *templateSource `yaml:"body"`
}

// templateSource selects exactly one inline string or local file.
type templateSource struct {
	// Inline contains template source, including an explicit empty reset.
	Inline yaml.Node `yaml:"inline"`
	// File references a template relative to the pinned configuration root.
	File yaml.Node `yaml:"file"`
}

// resolveReceiver translates the YAML receiver into the existing persisted receiver settings.
func (r *snapshotReader) resolveReceiver(node yaml.Node, name string) (ReceiverSpec, error) {
	var input receiverDocument
	if err := decodeSpec(node, &input); err != nil {
		return ReceiverSpec{}, err
	}

	if !input.Type.Valid() {
		return ReceiverSpec{}, errors.New("invalid receiver type")
	}

	result := ReceiverSpec{
		Name:         displayTitle(node, input.Title, name),
		Description:  input.Description,
		Kind:         input.Type,
		SkipMissing:  input.SkipMissing,
		SkipRestored: input.SkipRestored,
	}

	if err := r.inheritPreset(&result, input.Preset); err != nil {
		return ReceiverSpec{}, err
	}

	applyOverride(&result.Icon, input.Icon)

	if err := input.Settings.apply(&result.Settings); err != nil {
		return ReceiverSpec{}, err
	}

	result.Settings.Vars = mergeValues(result.Settings.Vars, input.Vars)
	if err := r.applyTemplates(&result, input.Templates); err != nil {
		return ReceiverSpec{}, err
	}

	return result, nil
}

// inheritPreset copies the catalog defaults without mutating the shared catalog.
func (r *snapshotReader) inheritPreset(result *ReceiverSpec, id string) error {
	result.Settings.Title = presets.Title
	result.Settings.Body = defaultBody(result.Kind)

	if id == "" {
		return nil
	}

	for _, preset := range r.catalog[string(result.Kind)] {
		if preset.ID == id {
			return applyPreset(result, preset)
		}
	}

	return errors.New("unknown or incompatible receiver preset")
}

// applyPreset copies connection defaults, templates and the existing preset editor schema.
func applyPreset(result *ReceiverSpec, preset presets.Preset) error {
	result.Icon = preset.Icon

	s := &result.Settings
	s.Preset = preset.ID
	s.PresetMetadata = &signal.PresetMetadata{
		Name:        preset.Name,
		Description: preset.Description,
		Vars:        maps.Clone(preset.Vars),
	}
	s.Vars = preset.Values()
	s.Title, s.Body = preset.Title, preset.Body

	if w := preset.Webhook; w != nil {
		s.URL, s.Method, s.Response = w.URL, w.Method, w.Response
		var err error
		s.Headers, err = canonicalHeaders(w.Headers)
		if err != nil {
			return err
		}
	}

	if e := preset.Email; e != nil {
		s.Host, s.Port, s.TLS, s.From = e.Host, e.Port, e.TLS, e.From
		s.To = append([]string(nil), e.To...)
	}

	return nil
}

// apply copies supplied fields, replacing lists and response rules rather than merging them.
func (o connectionOverrides) apply(s *signal.ReceiverSettings) error {
	applyOverride(&s.URL, o.URL)
	applyOverride(&s.Method, o.Method)
	applyOverride(&s.SigningKey, o.SigningKey)
	applyOverride(&s.Host, o.Host)
	applyOverride(&s.Port, o.Port)
	applyOverride(&s.User, o.User)
	applyOverride(&s.Password, o.Password)
	applyOverride(&s.From, o.From)
	applyOverride(&s.To, o.To)
	applyOverride(&s.TLS, o.TLS)
	applyOverride(&s.Response, o.Response)

	headers, err := canonicalHeaders(o.Headers)
	if err != nil {
		return err
	}
	s.Headers = mergeValues(s.Headers, headers)
	return nil
}

// applyOverride preserves inherited values unless the caller supplied a replacement.
func applyOverride[T any](target *T, value *T) {
	if value != nil {
		*target = *value
	}
}

// canonicalHeaders rejects ambiguous case-only duplicates and normalizes header names for merging.
func canonicalHeaders[T any](headers map[string]T) (map[string]T, error) {
	if headers == nil {
		return nil, nil
	}

	result := make(map[string]T, len(headers))
	seen := make(map[string]bool, len(headers))

	for name, value := range headers {
		key := strings.ToLower(name)
		if seen[key] {
			return nil, errors.New("duplicate case-insensitive HTTP header")
		}
		seen[key] = true
		result[http.CanonicalHeaderKey(name)] = value
	}

	return result, nil
}

// mergeValues inherits omitted maps, clears empty maps, and removes keys with null values.
func mergeValues(base map[string]string, overrides map[string]*string) map[string]string {
	if overrides == nil {
		return base
	}
	if len(overrides) == 0 {
		return nil
	}

	result := maps.Clone(base)
	if result == nil {
		result = make(map[string]string, len(overrides))
	}

	for key, value := range overrides {
		if value == nil {
			delete(result, key)
			continue
		}
		result[key] = *value
	}

	return result
}

// applyTemplates resolves each explicitly supplied source from the same directory snapshot.
func (r *snapshotReader) applyTemplates(result *ReceiverSpec, overrides templateOverrides) error {
	if overrides.Title != nil {
		value, err := r.readTemplate(*overrides.Title)
		if err != nil {
			return err
		}

		result.Settings.Title = value
		if value == "" {
			result.Settings.Title = presets.Title
		}
	}

	if overrides.Body != nil {
		value, err := r.readTemplate(*overrides.Body)
		if err != nil {
			return err
		}

		result.Settings.Body = value
		if value == "" {
			result.Settings.Body = defaultBody(result.Kind)
		}
	}

	return nil
}

// defaultBody selects the same built-in fallback used by notification delivery.
func defaultBody(kind signal.ReceiverKind) string {
	if kind == signal.ReceiverEmail {
		return presets.EmailBody
	}
	return presets.WebhookBody
}

// readTemplate accepts exactly one source and prevents resource files from being used as templates.
func (r *snapshotReader) readTemplate(source templateSource) (string, error) {
	if (source.Inline.Kind == 0) == (source.File.Kind == 0) {
		return "", errors.New("template requires exactly one of inline or file")
	}

	if source.Inline.Kind != 0 {
		if !stringScalar(&source.Inline) || len(source.Inline.Value) > maxTemplateBytes || !utf8.ValidString(source.Inline.Value) {
			return "", errors.New("invalid inline template or size limit exceeded")
		}
		return source.Inline.Value, nil
	}

	name := source.File.Value
	if !stringScalar(&source.File) || !validTemplatePath(name) {
		return "", errors.New("template file must be a relative path within the configuration directory")
	}

	body, err := r.readFile(name, maxTemplateBytes)
	if err != nil || !utf8.Valid(body) || strings.TrimSpace(string(body)) == "" {
		return "", errors.New("invalid, missing or unreadable template file")
	}

	return string(body), nil
}

// validTemplatePath rejects absolute paths, traversal, remote URLs and discoverable resource documents.
func validTemplatePath(name string) bool {
	return name != "." &&
		fs.ValidPath(name) &&
		!strings.ContainsAny(name, ":\\") &&
		(!isYAML(name) || strings.HasPrefix(name, "templates/"))
}
