package endpoint

import (
	"encoding/json"
	"net/url"
	"testing"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResponseStatusCodes(t *testing.T) {
	t.Parallel()

	t.Run("empty", func(t *testing.T) {
		t.Parallel()

		codes, err := responseStatusCodes("  ")
		require.NoError(t, err)
		assert.Nil(t, codes)
	})

	t.Run("valid codes", func(t *testing.T) {
		t.Parallel()

		codes, err := responseStatusCodes("100, 200, 599")
		require.NoError(t, err)
		assert.Equal(t, []int{100, 200, 599}, codes)
	})

	t.Run("invalid code", func(t *testing.T) {
		t.Parallel()

		codes, err := responseStatusCodes("200, 600")
		var fieldErr *signal.FieldError
		require.ErrorAs(t, err, &fieldErr)
		assert.Equal(t, "response_codes", fieldErr.Field)
		assert.Nil(t, codes)
	})

	t.Run("invalid number", func(t *testing.T) {
		t.Parallel()

		_, err := responseStatusCodes("200, invalid")
		var fieldErr *signal.FieldError
		require.ErrorAs(t, err, &fieldErr)
		assert.Equal(t, "response_codes", fieldErr.Field)
	})
}

func TestResponseTextFields(t *testing.T) {
	t.Parallel()

	t.Run("equals empty string", func(t *testing.T) {
		t.Parallel()

		form := url.Values{"response_operator": {"equals"}}

		matcher, err := responseTextFields(form)
		require.NoError(t, err)
		require.NotNil(t, matcher)
		require.NotNil(t, matcher.Equals)
		assert.Empty(t, *matcher.Equals)
		assert.Nil(t, matcher.Contains)
	})

	t.Run("contains", func(t *testing.T) {
		t.Parallel()

		form := url.Values{
			"response_operator": {"contains"},
			"response_text":     {"ok"},
		}

		matcher, err := responseTextFields(form)
		require.NoError(t, err)
		require.NotNil(t, matcher)
		require.NotNil(t, matcher.Contains)
		assert.Equal(t, "ok", *matcher.Contains)
		assert.Nil(t, matcher.Equals)
	})

	t.Run("unknown operator", func(t *testing.T) {
		t.Parallel()

		matcher, err := responseTextFields(url.Values{})
		var fieldErr *signal.FieldError
		require.ErrorAs(t, err, &fieldErr)
		assert.Equal(t, "response_operator", fieldErr.Field)
		assert.Nil(t, matcher)
	})
}

func TestResponseJSONFields(t *testing.T) {
	t.Parallel()

	t.Run("typed value and pointers", func(t *testing.T) {
		t.Parallel()

		form := url.Values{
			"response_pointer":       {"/ok"},
			"response_equals":        {"true"},
			"response_error_pointer": {"/error"},
		}

		matcher, err := responseJSONFields(form)
		require.NoError(t, err)
		require.NotNil(t, matcher)
		assert.Equal(t, "/ok", matcher.Pointer)
		assert.Equal(t, json.RawMessage("true"), matcher.Equals)
		assert.Equal(t, "/error", matcher.ErrorPointer)
	})

	t.Run("invalid JSON", func(t *testing.T) {
		t.Parallel()

		form := url.Values{"response_equals": {"invalid"}}

		matcher, err := responseJSONFields(form)
		var fieldErr *signal.FieldError
		require.ErrorAs(t, err, &fieldErr)
		assert.Equal(t, "response_equals", fieldErr.Field)
		assert.Nil(t, matcher)
	})
}

func TestResponseFields(t *testing.T) {
	t.Parallel()

	t.Run("default matcher", func(t *testing.T) {
		t.Parallel()

		rule, err := responseFields(url.Values{})
		require.NoError(t, err)
		assert.Equal(t, signal.ResponseRule{}, rule)
	})

	t.Run("status codes and JSON matcher", func(t *testing.T) {
		t.Parallel()

		form := url.Values{
			"response_codes":   {"200, 202"},
			"response_mode":    {"json"},
			"response_pointer": {"/ok"},
			"response_equals":  {"true"},
		}

		rule, err := responseFields(form)
		require.NoError(t, err)
		require.NotNil(t, rule.JSON)
		assert.Equal(t, []int{200, 202}, rule.StatusCodes)
		assert.Equal(t, "/ok", rule.JSON.Pointer)
		assert.Equal(t, json.RawMessage("true"), rule.JSON.Equals)
		assert.Nil(t, rule.Text)
	})

	t.Run("unknown mode", func(t *testing.T) {
		t.Parallel()

		form := url.Values{"response_mode": {"unknown"}}

		_, err := responseFields(form)
		var fieldErr *signal.FieldError
		require.ErrorAs(t, err, &fieldErr)
		assert.Equal(t, "response_mode", fieldErr.Field)
	})

	t.Run("status code errors take precedence", func(t *testing.T) {
		t.Parallel()

		form := url.Values{
			"response_codes": {"invalid"},
			"response_mode":  {"unknown"},
		}

		_, err := responseFields(form)
		var fieldErr *signal.FieldError
		require.ErrorAs(t, err, &fieldErr)
		assert.Equal(t, "response_codes", fieldErr.Field)
	})

	t.Run("invalid final rule", func(t *testing.T) {
		t.Parallel()

		form := url.Values{
			"response_mode":     {"text"},
			"response_operator": {"contains"},
		}

		_, err := responseFields(form)
		var fieldErr *signal.FieldError
		require.ErrorAs(t, err, &fieldErr)
		assert.Equal(t, "response_mode", fieldErr.Field)
	})
}
