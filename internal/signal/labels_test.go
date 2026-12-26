package signal

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateMetadata(t *testing.T) {
	t.Parallel()

	t.Run("optional metadata", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, validateMetadata(SaveRequest{}))
	})

	t.Run("case sensitive labels and empty values", func(t *testing.T) {
		t.Parallel()

		validationErr := validateMetadata(SaveRequest{
			Description: "Daily backup\nÄ",
			Labels: Labels{
				"Service.Name": "postgresql",
				"service.name": "",
			},
		})
		require.NoError(t, validationErr)
	})

	t.Run("description length", func(t *testing.T) {
		t.Parallel()

		validationErr := validateMetadata(SaveRequest{Description: strings.Repeat("ä", 2048)})
		require.NoError(t, validationErr)

		validationErr2 := validateMetadata(SaveRequest{Description: strings.Repeat("a", 2049)})
		assert.ErrorIs(t, validationErr2, ErrInvalid)
	})

	t.Run("description null byte", func(t *testing.T) {
		t.Parallel()

		assert.ErrorIs(t, validateMetadata(SaveRequest{Description: "a\x00b"}), ErrInvalid)
	})

	t.Run("too many labels", func(t *testing.T) {
		t.Parallel()

		labels := Labels{}
		for i := range 33 {
			labels[strings.Repeat("a", i+1)] = ""
		}
		assert.ErrorIs(t, validateMetadata(SaveRequest{Labels: labels}), ErrInvalid)
	})

	t.Run("invalid key", func(t *testing.T) {
		t.Parallel()

		validationErr := validateMetadata(SaveRequest{Labels: Labels{"bad key": "x"}})
		assert.ErrorIs(t, validationErr, ErrInvalid)
		assert.ErrorIs(t, validateMetadata(SaveRequest{Labels: Labels{"": "x"}}), ErrInvalid)

		validationErr2 := validateMetadata(SaveRequest{Labels: Labels{strings.Repeat("k", 65): "x"}})
		assert.ErrorIs(t, validationErr2, ErrInvalid)
	})

	t.Run("invalid value", func(t *testing.T) {
		t.Parallel()

		validationErr := validateMetadata(SaveRequest{Labels: Labels{"service": strings.Repeat("a", 257)}})
		assert.ErrorIs(t, validationErr, ErrInvalid)

		validationErr2 := validateMetadata(SaveRequest{Labels: Labels{"service": "a\nb"}})
		assert.ErrorIs(t, validationErr2, ErrInvalid)
	})
}

func TestLabelsUnmarshalJSON(t *testing.T) {
	t.Parallel()

	t.Run("string map", func(t *testing.T) {
		t.Parallel()

		var labels Labels
		decodeErr := json.Unmarshal([]byte(`{"environment":"production","empty":""}`), &labels)
		require.NoError(t, decodeErr)
		assert.Equal(t, Labels{"environment": "production", "empty": ""}, labels)
	})

	t.Run("duplicate key", func(t *testing.T) {
		t.Parallel()

		var labels Labels
		decodeErr := json.Unmarshal([]byte(`{"environment":"a","environment":"b"}`), &labels)
		require.Error(t, decodeErr)
	})

	t.Run("escaped duplicate does not replace existing labels", func(t *testing.T) {
		t.Parallel()

		labels := Labels{"existing": "value"}
		err := json.Unmarshal([]byte(`{"key":"first","\u006bey":"second"}`), &labels)
		require.ErrorIs(t, err, errDuplicateLabelKey)
		assert.Equal(t, Labels{"existing": "value"}, labels)
	})

	t.Run("null value", func(t *testing.T) {
		t.Parallel()

		var labels Labels
		require.Error(t, json.Unmarshal([]byte(`{"environment":null}`), &labels))
	})

	t.Run("non-string value", func(t *testing.T) {
		t.Parallel()

		var labels Labels
		require.Error(t, json.Unmarshal([]byte(`{"environment":true}`), &labels))
	})

	t.Run("null map", func(t *testing.T) {
		t.Parallel()

		var labels Labels
		require.Error(t, json.Unmarshal([]byte(`null`), &labels))
	})
}
