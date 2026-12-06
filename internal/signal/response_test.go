package signal

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func TestResponseRule(t *testing.T) {
	t.Parallel()

	t.Run("preserves boolean type through YAML and JSON", func(t *testing.T) {
		t.Parallel()

		var rule ResponseRule
		decodeErr := yaml.Unmarshal(
			[]byte("json:\n  pointer: /ok\n  equals: true\n  error-pointer: /error\n"),
			&rule,
		)
		require.NoError(t, decodeErr)

		encoded, err := json.Marshal(rule)
		require.NoError(t, err)

		var decoded ResponseRule
		require.NoError(t, json.Unmarshal(encoded, &decoded))
		require.NoError(t, decoded.Rule().Validate())
		require.NoError(t, decoded.Rule().Evaluate(200, []byte(`{"ok":true}`)))
		require.Error(t, decoded.Rule().Evaluate(200, []byte(`{"ok":"true"}`)))
	})

	t.Run("accepts explicit null", func(t *testing.T) {
		t.Parallel()

		var rule ResponseRule
		decodeErr := yaml.Unmarshal([]byte("json:\n  pointer: /value\n  equals: null\n"), &rule)
		require.NoError(t, decodeErr)
		require.NoError(t, rule.Rule().Evaluate(200, []byte(`{"value":null}`)))
	})

	t.Run("rejects unknown matcher keys", func(t *testing.T) {
		t.Parallel()

		var rule ResponseRule
		decodeErr := yaml.Unmarshal(
			[]byte("json:\n  pointer: /ok\n  equals: true\n  unknown: value\n"),
			&rule,
		)
		require.Error(t, decodeErr)
	})

	t.Run("rejects duplicate matcher keys", func(t *testing.T) {
		t.Parallel()

		var matcher ResponseJSON
		err := yaml.Unmarshal([]byte("pointer: /ok\nequals: true\nequals: false\n"), &matcher)
		require.ErrorContains(t, err, "duplicate JSON response field")
	})

	t.Run("preserves structured values", func(t *testing.T) {
		t.Parallel()

		var matcher ResponseJSON
		err := yaml.Unmarshal([]byte("pointer: /data\nequals: [true, 42, null, string]\n"), &matcher)
		require.NoError(t, err)
		assert.JSONEq(t, `[true,42,null,"string"]`, string(matcher.Equals))
	})

	t.Run("defaults to HTTP 2xx", func(t *testing.T) {
		t.Parallel()

		var rule ResponseRule
		assert.NoError(t, rule.Rule().Evaluate(204, nil))
		assert.Error(t, rule.Rule().Evaluate(302, nil))
	})
}

func TestValidHTTPStatusCode(t *testing.T) {
	t.Parallel()

	t.Run("inclusive bounds", func(t *testing.T) {
		t.Parallel()

		assert.True(t, ValidHTTPStatusCode(MinHTTPStatusCode))
		assert.True(t, ValidHTTPStatusCode(MaxHTTPStatusCode))
	})

	t.Run("outside bounds", func(t *testing.T) {
		t.Parallel()

		assert.False(t, ValidHTTPStatusCode(MinHTTPStatusCode-1))
		assert.False(t, ValidHTTPStatusCode(MaxHTTPStatusCode+1))
	})
}
