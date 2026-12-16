package signal

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/pkg/ascii"
)

const (
	// maxPresetVariables bounds the number of preset-defined fields.
	maxPresetVariables = 64
	// maxPresetOptions bounds the number of choices in a select field.
	maxPresetOptions = 64
	// maxPresetMetadataLength bounds metadata text in bytes.
	maxPresetMetadataLength = 4096
	// maxPresetMetadataBytes bounds the complete serialized editor schema.
	maxPresetMetadataBytes = 64 * 1024
	// colorHexLength is the length of an RGB hex color including its hash.
	colorHexLength = 7
	// maxPresetOrder bounds the display-order index.
	maxPresetOrder = 10000
)

// VariableOption describes one selectable string value.
type VariableOption struct {
	// Value is the string passed to the template.
	Value string `json:"value" yaml:"value"`
	// Label is the displayed option text.
	Label string `json:"label" yaml:"label"`
}

// VariableDefinition describes a preset-defined string variable and its editor control.
type VariableDefinition struct {
	// Label is the human-readable field name.
	Label string `json:"label" yaml:"label"`
	// Description explains the variable's purpose.
	Description string `json:"description" yaml:"description"`
	// Default is the value copied when applying a preset.
	Default string `json:"default" yaml:"default"`
	// Type selects text, color, textarea, select, boolean or number input.
	Type VariableType `json:"type" yaml:"type"`
	// Required disallows an empty value on save.
	Required bool `json:"required" yaml:"required"`
	// Placeholder supplies an optional input hint.
	Placeholder string `json:"placeholder" yaml:"placeholder"`
	// Order controls display order; zero sorts after explicit positive orders.
	Order int `json:"order" yaml:"order"`
	// Options contains choices for a select input only.
	Options []VariableOption `json:"options,omitempty" yaml:"options"`
}

// PresetMetadata is an independent editor snapshot copied when a preset is applied.
type PresetMetadata struct {
	// Name is the original preset's display name.
	Name string `json:"name"`
	// Description explains the original integration.
	Description string `json:"description"`
	// Vars describes the preset-defined fields independently of the live catalog.
	Vars map[string]VariableDefinition `json:"vars"`
}

// JSON serializes metadata for an escaped HTML form value.
func (p PresetMetadata) JSON() (string, error) {
	data, err := json.Marshal(p)
	return string(data), err
}

// Validate checks the metadata shape without requiring a destination or entered values.
func (p PresetMetadata) Validate() error {
	if !p.validSize() {
		return InvalidField("preset_metadata", "Preset metadata exceeds its size limits.")
	}
	for name, definition := range p.Vars {
		if !validLabelKey(name) {
			return InvalidField("preset_metadata", "Invalid preset variable name.")
		}
		if err := definition.validate(); err != nil {
			return InvalidField("preset_metadata", fmt.Sprintf("Invalid definition for %s: %s", name, err))
		}
	}
	encoded, err := json.Marshal(p)
	if err != nil || len(encoded) > maxPresetMetadataBytes {
		return InvalidField("preset_metadata", "Preset metadata exceeds its size limits.")
	}
	return nil
}

// validate checks control metadata, choices and any nonempty default.
func (d VariableDefinition) validate() error {
	for _, value := range []string{d.Label, d.Description, d.Default, d.Placeholder} {
		if len(value) > maxPresetMetadataLength {
			return fmt.Errorf("field metadata is too long")
		}
	}
	if d.Order < 0 || d.Order > maxPresetOrder {
		return fmt.Errorf("invalid display order")
	}
	switch d.Type {
	case "", VariableText, VariableTextarea, VariableColor, VariableBoolean, VariableNumber, VariableSelect:
	default:
		return fmt.Errorf("unknown input type")
	}
	if err := d.validateOptions(); err != nil {
		return err
	}

	if d.Default != "" && !validUnresolvedVariable(d, d.Default) {
		return fmt.Errorf("default does not match input type")
	}
	return nil
}

// validateOptions checks that choices are unique and only used for select controls.
func (d VariableDefinition) validateOptions() error {
	if d.Type != VariableSelect && len(d.Options) != 0 {
		return fmt.Errorf("options require a select input")
	}

	if d.Type != VariableSelect {
		return nil
	}

	if len(d.Options) == 0 || len(d.Options) > maxPresetOptions {
		return fmt.Errorf("select requires a bounded list of options")
	}

	seen := map[string]bool{}
	for _, option := range d.Options {
		if !option.valid() || seen[option.Value] {
			return fmt.Errorf("select choices must be unique and nonempty")
		}
		seen[option.Value] = true
	}

	return nil
}

// validValue checks a nonempty value according to the declared control type.
func (d VariableDefinition) validValue(value string) bool {
	switch d.Type {
	case VariableColor:
		if len(value) != colorHexLength || value[0] != '#' {
			return false
		}
		return ascii.All(value[1:], ascii.IsHexDigit[byte], "")
	case VariableBoolean:
		return value == "true" || value == "false"
	case VariableNumber:
		return validPresetNumber(value)
	case VariableSelect:
		for _, option := range d.Options {
			if option.Value == value {
				return true
			}
		}
		return false
	default:
		return true
	}
}

// validPresetNumber accepts finite decimal and exponent forms supported by numeric HTML inputs.
func validPresetNumber(value string) bool {
	// ParseFloat also accepts hexadecimal floats, underscores and a leading plus.
	if !ascii.All(value, ascii.IsDigit[byte], ".eE+-") || strings.HasPrefix(value, "+") {
		return false
	}

	// HTML number inputs require a digit after a decimal point, even before an exponent.
	mantissa := value
	if index := strings.IndexAny(value, "eE"); index >= 0 {
		mantissa = value[:index]
	}
	if strings.HasSuffix(mantissa, ".") {
		return false
	}

	number, err := strconv.ParseFloat(value, 64)
	return err == nil && !math.IsNaN(number) && !math.IsInf(number, 0)
}

// ValidatePresetVariables checks a copied schema and the values submitted with it.
func ValidatePresetVariables(settings ReceiverSettings) error {
	return validatePresetVariables(settings, true)
}

// ValidateResolvedPresetVariables checks actual values after one-pass credential resolution.
func ValidateResolvedPresetVariables(settings ReceiverSettings) error {
	return validatePresetVariables(settings, false)
}

// validatePresetVariables checks literal values immediately and defers reference values until delivery.
func validatePresetVariables(settings ReceiverSettings, allowReferences bool) error {
	if settings.PresetMetadata == nil {
		return nil
	}

	if err := settings.PresetMetadata.Validate(); err != nil {
		return err
	}

	for name, definition := range settings.PresetMetadata.Vars {
		if err := validatePresetVariable(name, definition, settings.Vars[name], allowReferences); err != nil {
			return err
		}
	}

	return nil
}

// validatePresetVariable distinguishes optional values, deferred references and typed literals.
func validatePresetVariable(name string, definition VariableDefinition, value string, allowReferences bool) error {
	if value == "" && !definition.Required {
		return nil
	}

	if allowReferences && strings.Contains(value, "${") {
		if !validVariableReference(value) {
			return InvalidField("var_value", "Use valid ${name} references.")
		}
		return nil
	}

	if !definition.validSubmittedValue(value) {
		return InvalidField("var_value", fmt.Sprintf("Enter a valid value for %s.", name))
	}
	return nil
}

// validVariableReference checks reference syntax without reading credentials.
func validVariableReference(value string) bool {
	if !strings.Contains(value, "${") {
		return false
	}
	_, err := secret.Expand(value, func(string) (string, error) { return "sample", nil })
	return err == nil
}

// validUnresolvedVariable accepts a literal or a syntactically valid reference in preset defaults.
func validUnresolvedVariable(d VariableDefinition, value string) bool {
	if strings.Contains(value, "${") {
		return validVariableReference(value)
	}
	return d.validValue(value)
}

// sampleValue supplies a representative typed value without consulting a credential source.
func (d VariableDefinition) sampleValue() string {
	if d.Default != "" && !strings.Contains(d.Default, "${") && d.validValue(d.Default) {
		return d.Default
	}
	switch d.Type {
	case VariableColor:
		return "#000000"
	case VariableBoolean:
		return "true"
	case VariableNumber:
		return "1"
	case VariableSelect:
		if len(d.Options) > 0 {
			return d.Options[0].Value
		}
	}
	return "secret-value"
}

// VariableType selects a preset editor control and its value validation.
type VariableType string

const (
	// VariableText selects a single-line text field.
	VariableText VariableType = "text"
	// VariableTextarea selects a multiline text field.
	VariableTextarea VariableType = "textarea"
	// VariableColor selects a hexadecimal color field.
	VariableColor VariableType = "color"
	// VariableBoolean selects a checkbox.
	VariableBoolean VariableType = "boolean"
	// VariableNumber selects a numeric field.
	VariableNumber VariableType = "number"
	// VariableSelect selects a fixed choice field.
	VariableSelect VariableType = "select"
)

// validSize bounds preset names, descriptions and variable counts before encoding.
func (p PresetMetadata) validSize() bool {
	return len(p.Name) <= maxPresetMetadataLength &&
		len(p.Description) <= maxPresetMetadataLength &&
		len(p.Vars) <= maxPresetVariables
}

// valid checks the size and nonempty value of a select option.
func (o VariableOption) valid() bool {
	return o.Value != "" &&
		len(o.Value) <= maxPresetMetadataLength &&
		len(o.Label) <= maxPresetMetadataLength
}

// validSubmittedValue checks required input and the declared editor type.
func (d VariableDefinition) validSubmittedValue(value string) bool {
	if d.Required && strings.TrimSpace(value) == "" {
		return false
	}
	return d.validValue(value)
}
