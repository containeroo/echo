package frontend

import (
	"fmt"
	"net/textproto"
	"net/url"
	"strings"

	"github.com/containeroo/echo/internal/signal"
)

// pairField identifies the key input for repeated form rows.
type pairField string

const (
	// headerName uses case-insensitive HTTP field names.
	headerName pairField = "header_name"
	// variableName identifies a case-sensitive template variable.
	variableName pairField = "var_name"
	// labelKey identifies a case-sensitive signal label.
	labelKey pairField = "label_key"
)

// invalidName reports a missing or duplicate key using the editor's terminology.
func (field pairField) invalidName(row int, name string) error {
	switch field {
	case headerName:
		if name == "" {
			return signal.InvalidField(string(field), fmt.Sprintf("Enter a name for header row %d.", row))
		}
		return signal.InvalidField(string(field), fmt.Sprintf("Header %q appears more than once.", name))
	case variableName:
		if name == "" {
			return signal.InvalidField(string(field), "Enter a variable name.")
		}
		return signal.InvalidField(string(field), "Duplicate template variable name.")
	default:
		if name == "" {
			return signal.InvalidField(string(field), "Enter a label key.")
		}
		return signal.InvalidField(string(field), "Label keys must be unique.")
	}
}

// parse ignores blank rows and preserves values verbatim.
func (field pairField) parse(names, values []string, incomplete string) (map[string]string, error) {
	if len(names) != len(values) {
		return nil, signal.InvalidField(string(field), incomplete)
	}

	pairs := make(map[string]string, len(names))
	for i, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" && values[i] == "" {
			continue
		}

		if field == headerName {
			name = textproto.CanonicalMIMEHeaderKey(name)
		}
		if _, exists := pairs[name]; name == "" || exists {
			return nil, field.invalidName(i+1, name)
		}

		pairs[name] = values[i]
	}
	return pairs, nil
}

// headerFields canonicalizes HTTP names before checking for duplicates.
func headerFields(names, values []string) (map[string]string, error) {
	return headerName.parse(names, values, "Incomplete webhook header row.")
}

// variableFields preserves case-sensitive template variable names.
func variableFields(names, values []string) (map[string]string, error) {
	return variableName.parse(names, values, "Incomplete template variable row.")
}

// labelsFromForm keeps label keys case-sensitive.
func labelsFromForm(form url.Values) (signal.Labels, error) {
	return labelKey.parse(form["label_key"], form["label_value"], "Incomplete label row.")
}
