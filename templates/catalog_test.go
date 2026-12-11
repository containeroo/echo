package templates

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoad(t *testing.T) {
	t.Parallel()

	t.Run("later directories override a complete preset", func(t *testing.T) {
		t.Parallel()

		first, second := t.TempDir(), t.TempDir()
		writePreset(t, first, "name: First\n")
		writePreset(t, second, "name: Second\n")
		catalog, err := Load([]string{first, second})
		require.NoError(t, err)
		require.NotEmpty(t, catalog["webhook"])
		assert.Equal(t, "default", catalog["webhook"][0].ID)
		assert.Equal(t, "Second", catalog["webhook"][0].Name)
		assert.Equal(t, second, catalog["webhook"][0].Body)
		require.Len(t, catalog["email"], 1)
	})

	t.Run("loads typed JSON response criteria", func(t *testing.T) {
		t.Parallel()

		catalog, err := Load(nil)
		require.NoError(t, err)
		for _, preset := range catalog["webhook"] {
			if preset.ID != "slack-bot" {
				continue
			}

			require.NotNil(t, preset.Webhook)
			require.NotNil(t, preset.Webhook.Response.JSON)
			assert.JSONEq(t, `true`, string(preset.Webhook.Response.JSON.Equals))
			assert.Equal(t, "", preset.Values()["channel"])
			assert.True(t, preset.Vars["channel"].Required)
			assert.Equal(t, signal.VariableColor, preset.Vars["status_color_missing"].Type)
			assert.Less(t, preset.Vars["channel"].Order, preset.Vars["status_color_missing"].Order)
			return
		}

		require.FailNow(t, "Slack Bot preset missing")
	})

	t.Run("rejects invalid variable definitions", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writePreset(t, dir, "name: Invalid\nvars:\n  color:\n    type: color\n    default: red\n")
		_, err := Load([]string{dir})
		require.Error(t, err)
	})

	t.Run("rejects unknown YAML fields", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writePreset(t, dir, "name: Invalid\nunknown: true\n")
		_, err := Load([]string{dir})
		require.Error(t, err)
	})

	t.Run("rejects duplicate YAML fields", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writePreset(t, dir, "name: First\nname: Second\n")
		_, err := Load([]string{dir})
		require.Error(t, err)
	})

	t.Run("rejects multiple documents", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writePreset(t, dir, "name: First\n---\nname: Second\n")
		_, err := Load([]string{dir})
		require.Error(t, err)
	})

	t.Run("rejects missing directory", func(t *testing.T) {
		t.Parallel()

		_, err := Load([]string{filepath.Join(t.TempDir(), "missing")})
		require.Error(t, err)
	})
}

// writePreset writes preset files into the temporary template directory.
func writePreset(t *testing.T, dir, metadata string) {
	t.Helper()

	root := filepath.Join(dir, "webhook", "default")
	require.NoError(t, os.MkdirAll(root, 0o700))

	writeErr := os.WriteFile(filepath.Join(root, "preset.yaml"), []byte(metadata), 0o600)
	require.NoError(t, writeErr)

	writeErr2 := os.WriteFile(filepath.Join(root, "title.tmpl"), []byte("{{ .SignalTitle }}"), 0o600)
	require.NoError(t, writeErr2)

	writeErr3 := os.WriteFile(filepath.Join(root, "body.tmpl"), []byte(dir), 0o600)
	require.NoError(t, writeErr3)
}
