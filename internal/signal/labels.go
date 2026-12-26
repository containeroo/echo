package signal

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/containeroo/echo/pkg/ascii"
)

var (
	// errLabelsNotObject indicates that labels must be an object.
	errLabelsNotObject = errors.New("labels must be an object")

	// errInvalidLabelKey indicates that invalid label key.
	errInvalidLabelKey = errors.New("invalid label key")

	// errDuplicateLabelKey indicates that duplicate label key.
	errDuplicateLabelKey = errors.New("duplicate label key")

	// errInvalidLabelValueType indicates that label values must be strings.
	errInvalidLabelValueType = errors.New("label values must be strings")
)

const (
	// maxDescriptionLength bounds signal descriptions in Unicode characters.
	maxDescriptionLength = 2048
	// maxLabelsPerSignal bounds the number of labels per signal.
	maxLabelsPerSignal = 32
	// maxLabelKeyLength bounds ASCII label keys.
	maxLabelKeyLength = 64
	// maxLabelValueLength bounds label values in Unicode characters.
	maxLabelValueLength = 256
)

// Labels holds case-sensitive signal metadata; values are strings, not credentials.
type Labels map[string]string

// UnmarshalJSON rejects duplicate keys and non-string values before saving labels.
func (l *Labels) UnmarshalJSON(data []byte) error {
	if !json.Valid(data) || bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return errLabelsNotObject
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return errLabelsNotObject
	}

	labels := make(Labels)
	for decoder.More() {
		if err := decodeLabel(decoder, labels); err != nil {
			return err
		}
	}
	if _, err := decoder.Token(); err != nil {
		return err
	}
	*l = labels
	return nil
}

// decodeLabel adds a unique string-valued entry to the temporary label map.
func decodeLabel(decoder *json.Decoder, labels Labels) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	key, ok := token.(string)
	if !ok {
		return errInvalidLabelKey
	}
	if _, exists := labels[key]; exists {
		return errDuplicateLabelKey
	}

	var value *string
	if err := decoder.Decode(&value); err != nil {
		return err
	}
	if value == nil {
		return errInvalidLabelValueType
	}
	labels[key] = *value
	return nil
}

// validateMetadata bounds signal descriptions and label maps before persistence.
func validateMetadata(m SaveRequest) error {
	if !validDescription(m.Description) {
		return InvalidField("description", fmt.Sprintf("Use at most %d characters without null bytes.", maxDescriptionLength))
	}
	if len(m.Labels) > maxLabelsPerSignal {
		return InvalidField("label_key", fmt.Sprintf("Use at most %d labels.", maxLabelsPerSignal))
	}
	for key, value := range m.Labels {
		if !validLabelKey(key) {
			return InvalidField("label_key", fmt.Sprintf("Use 1–%d letters, digits, underscores, hyphens or dots for a label key.", maxLabelKeyLength))
		}
		if !validLabelValue(value) {
			return InvalidField("label_value", fmt.Sprintf("Use at most %d characters without control characters for a label value.", maxLabelValueLength))
		}
	}
	return nil
}

// validLabelKey accepts bounded ASCII label keys.
func validLabelKey(key string) bool {
	return len(key) > 0 && len(key) <= maxLabelKeyLength && ascii.All(key, ascii.IsAlphanumeric[byte], "_.-")
}

// validLabelValue permits empty values but rejects oversized or control-containing text.
func validLabelValue(value string) bool {
	return utf8.ValidString(value) && utf8.RuneCountInString(value) <= maxLabelValueLength && !strings.ContainsFunc(value, unicode.IsControl)
}

// validDescription accepts bounded UTF-8 descriptions without null bytes.
func validDescription(value string) bool {
	return utf8.ValidString(value) && utf8.RuneCountInString(value) <= maxDescriptionLength && !strings.ContainsRune(value, 0)
}
