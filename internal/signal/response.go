package signal

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/containeroo/notifykit/response"
	"go.yaml.in/yaml/v4"
)

const (
	// MinHTTPStatusCode is the lowest accepted HTTP response status code.
	MinHTTPStatusCode = 100
	// MaxHTTPStatusCode is the highest accepted HTTP response status code.
	MaxHTTPStatusCode = 599
)

// ResponseRule stores webhook acceptance criteria in JSON and YAML configuration.
type ResponseRule struct {
	// StatusCodes overrides the default acceptance of HTTP 2xx.
	StatusCodes []int `json:"status_codes,omitempty" yaml:"status-codes,omitempty"`
	// Text matches an entire response or a substring.
	Text *ResponseText `json:"text,omitempty" yaml:"text,omitempty"`
	// JSON matches a typed JSON value at a pointer.
	JSON *ResponseJSON `json:"json,omitempty" yaml:"json,omitempty"`
}

// ResponseText selects exactly one text comparison.
type ResponseText struct {
	// Equals matches the complete response, including an empty string.
	Equals *string `json:"equals,omitempty" yaml:"equals,omitempty"`
	// Contains matches a nonempty substring.
	Contains *string `json:"contains,omitempty" yaml:"contains,omitempty"`
}

// ResponseJSON describes a typed value comparison and optional error extraction.
type ResponseJSON struct {
	// Pointer selects the JSON value using RFC 6901 syntax.
	Pointer string `json:"pointer" yaml:"pointer"`
	// Equals preserves the JSON value and its type.
	Equals json.RawMessage `json:"equals" yaml:"-"`
	// ErrorPointer selects an optional scalar error value.
	ErrorPointer string `json:"error_pointer,omitempty" yaml:"error-pointer,omitempty"`
}

// UnmarshalYAML converts a YAML value to JSON without stringifying booleans or numbers.
func (r *ResponseJSON) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("JSON response matcher must be a mapping")
	}
	*r = ResponseJSON{}
	seen := map[string]bool{}
	for i := 0; i < len(node.Content); i += 2 {
		key, value := node.Content[i].Value, node.Content[i+1]
		if seen[key] {
			return fmt.Errorf("duplicate JSON response field %q", key)
		}
		seen[key] = true
		if err := r.decodeField(key, value); err != nil {
			return err
		}
	}
	return nil
}

// decodeField decodes one supported JSON response matcher field.
func (r *ResponseJSON) decodeField(key string, value *yaml.Node) error {
	switch key {
	case "pointer":
		return value.Load(&r.Pointer)
	case "error-pointer":
		return value.Load(&r.ErrorPointer)
	case "equals":
		encoded, err := decodeJSONValue(value)
		if err != nil {
			return err
		}
		r.Equals = encoded
		return nil
	default:
		return fmt.Errorf("unknown JSON response field %q", key)
	}
}

// decodeJSONValue preserves the YAML scalar or collection type in its JSON representation.
func decodeJSONValue(node *yaml.Node) (json.RawMessage, error) {
	var decoded any
	if err := node.Load(&decoded); err != nil {
		return nil, err
	}
	return json.Marshal(decoded)
}

// Rule converts persisted configuration to Notifykit's native validator.
func (r ResponseRule) Rule() response.Rule {
	rule := response.Rule{StatusCodes: r.StatusCodes}
	if r.Text != nil {
		rule.Text = &response.Text{Equals: r.Text.Equals, Contains: r.Text.Contains}
	}
	if r.JSON != nil {
		rule.JSON = &response.JSON{
			Pointer:      r.JSON.Pointer,
			Equals:       r.JSON.Equals,
			ErrorPointer: r.JSON.ErrorPointer,
		}
	}
	return rule
}

// Mode identifies the configured body matcher for the receiver editor.
func (r ResponseRule) Mode() string {
	if r.JSON != nil {
		return "json"
	}
	if r.Text != nil {
		return "text"
	}
	return "none"
}

// Codes displays the accepted status codes as a comma-separated list.
func (r ResponseRule) Codes() string {
	parts := make([]string, len(r.StatusCodes))
	for i, code := range r.StatusCodes {
		parts[i] = fmt.Sprint(code)
	}
	return strings.Join(parts, ", ")
}

// Operator identifies the configured text comparison.
func (r ResponseText) Operator() string {
	if r.Contains != nil {
		return "contains"
	}
	return "equals"
}

// Value displays the expected text, including empty values.
func (r ResponseText) Value() string {
	if r.Contains != nil {
		return *r.Contains
	}
	if r.Equals != nil {
		return *r.Equals
	}
	return ""
}

// Expected displays the JSON comparison value without converting its type.
func (r ResponseJSON) Expected() string { return string(r.Equals) }

// ValidHTTPStatusCode checks the inclusive HTTP response status range.
func ValidHTTPStatusCode(code int) bool {
	return code >= MinHTTPStatusCode && code <= MaxHTTPStatusCode
}

// Configured reports whether the receiver overrides default webhook response acceptance.
func (r ResponseRule) Configured() bool {
	return len(r.StatusCodes) != 0 || r.JSON != nil || r.Text != nil
}
