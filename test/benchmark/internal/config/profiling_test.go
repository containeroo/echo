package config

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProfilingValidation(t *testing.T) {
	t.Parallel()
	settings := Profiling{
		Mode:     "cpu",
		URL:      "http://127.0.0.1:12345",
		Duration: 30 * time.Second,
		Token:    strings.Repeat("a", 64),
	}

	t.Run("valid", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, settings.Validate(time.Minute, "result.json"))
	})

	t.Run("disabled", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, (Profiling{}).Validate(time.Second, ""))
	})

	t.Run("capture exceeds window", func(t *testing.T) {
		t.Parallel()
		assert.Error(t, settings.Validate(31*time.Second, "result.json"))
	})

	t.Run("missing output", func(t *testing.T) {
		t.Parallel()
		assert.Error(t, settings.Validate(time.Minute, ""))
	})

	t.Run("missing token", func(t *testing.T) {
		t.Parallel()
		invalid := settings
		invalid.Token = ""
		assert.Error(t, invalid.Validate(time.Minute, "result.json"))
	})

	rejectURL := func(t *testing.T, address string) {
		t.Helper()
		invalid := settings
		invalid.URL = address
		assert.Error(t, invalid.Validate(time.Minute, "result.json"))
	}

	t.Run("rejects hostname", func(t *testing.T) {
		t.Parallel()
		rejectURL(t, "http://localhost:12345")
	})

	t.Run("rejects non-loopback IP", func(t *testing.T) {
		t.Parallel()
		rejectURL(t, "http://192.0.2.1:12345")
	})

	t.Run("rejects missing port", func(t *testing.T) {
		t.Parallel()
		rejectURL(t, "http://127.0.0.1")
	})

	t.Run("rejects zero port", func(t *testing.T) {
		t.Parallel()
		rejectURL(t, "http://127.0.0.1:0")
	})

	t.Run("rejects oversized port", func(t *testing.T) {
		t.Parallel()
		rejectURL(t, "http://127.0.0.1:65536")
	})

	t.Run("rejects HTTPS", func(t *testing.T) {
		t.Parallel()
		rejectURL(t, "https://127.0.0.1:12345")
	})

	t.Run("rejects credentials", func(t *testing.T) {
		t.Parallel()
		rejectURL(t, "http://user@127.0.0.1:12345")
	})

	t.Run("rejects path", func(t *testing.T) {
		t.Parallel()
		rejectURL(t, "http://127.0.0.1:12345/path")
	})

	t.Run("rejects query", func(t *testing.T) {
		t.Parallel()
		rejectURL(t, "http://127.0.0.1:12345?x=y")
	})

	t.Run("rejects fragment", func(t *testing.T) {
		t.Parallel()
		rejectURL(t, "http://127.0.0.1:12345#fragment")
	})
}
