package configuration

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/containeroo/echo/internal/signal"
	presets "github.com/containeroo/echo/templates"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// slackYAML defines a minimal Slack Bot receiver with its required variable.
const slackYAML = `version: 1
kind: Receiver
metadata:
  name: slack
  scope: global
spec:
  type: webhook
  preset: slack-bot
  settings:
    headers:
      authorization: Bearer ${slack-token}
  vars:
    channel: C0123456789
`

func TestPresetReceiver(t *testing.T) {
	t.Parallel()
	catalog, err := presets.Load(nil)
	require.NoError(t, err)

	t.Run("minimal Slack Bot inherits complete settings and metadata", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "configuration.yaml", manifestYAML)
		writeResource(t, dir, "receivers/slack.yaml", slackYAML)
		cfg, err := loadTestConfiguration(t, dir, catalog)
		require.NoError(t, err)
		require.Len(t, cfg.Receivers, 1)
		r := cfg.Receivers[0].Spec.Record()
		assert.Equal(t, "slack", r.Name)
		assert.Equal(t, "slack", r.Icon)
		assert.Equal(t, "https://slack.com/api/chat.postMessage", r.Settings.URL)
		assert.Equal(t, "POST", r.Settings.Method)
		assert.Equal(t, map[string]string{"Authorization": "Bearer ${slack-token}", "Content-Type": "application/json"}, r.Settings.Headers)
		assert.Equal(t, "C0123456789", r.Settings.Vars["channel"])
		assert.Equal(t, "Missing", r.Settings.Vars["status_label_missing"])
		assert.Equal(t, "slack-bot", r.Settings.Preset)
		require.NotNil(t, r.Settings.PresetMetadata)
		assert.True(t, r.Settings.PresetMetadata.Vars["channel"].Required)
		require.NotNil(t, r.Settings.Response.JSON)
		assert.JSONEq(t, "true", string(r.Settings.Response.JSON.Equals))
		assert.NotEmpty(t, r.Settings.Title)
		assert.NotEmpty(t, r.Settings.Body)
		for _, p := range catalog["webhook"] {
			if p.ID == "slack-bot" {
				assert.Equal(t, "Bearer TOKEN", p.Webhook.Headers["Authorization"])
				assert.Empty(t, p.Values()["channel"])
			}
		}
	})

	t.Run("required preset variables accept secret references without resolution", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		body := strings.Replace(slackYAML, "channel: C0123456789", "channel: '${slack-channel}'", 1)
		writeResource(t, dir, "resources.yaml", manifestYAML+"---\n"+body)
		cfg, err := loadTestConfiguration(t, dir, catalog)
		require.NoError(t, err)
		r := cfg.Receivers[0].Spec.Record()
		assert.Equal(t, "${slack-channel}", r.Settings.Vars["channel"])
		names, err := signal.ReceiverSecretNames(r)
		require.NoError(t, err)
		assert.Contains(t, names, "slack-channel")
	})

	t.Run("explicit empty maps clear headers and response", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		body := strings.Replace(slackYAML, "    headers:\n      authorization: Bearer ${slack-token}", "    headers: {}\n    response: {}\n    method: ''", 1)
		body = strings.Replace(body, "  preset: slack-bot", "  preset: slack-bot\n  icon: ''\n  skip-missing: false", 1)
		writeResource(t, dir, "resources.yaml", manifestYAML+"---\n"+body)
		cfg, err := loadTestConfiguration(t, dir, catalog)
		require.NoError(t, err)
		r := cfg.Receivers[0].Spec.Record()
		assert.Empty(t, r.Settings.Headers)
		assert.False(t, r.Settings.Response.Configured())
		assert.Empty(t, r.Settings.Method)
		assert.Empty(t, r.Icon)
		assert.False(t, r.SkipMissing)
	})

	t.Run("null removes one key and an empty value is preserved", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		body := strings.Replace(slackYAML, "      authorization: Bearer ${slack-token}", "      authorization: null\n      X-Optional: ''", 1)
		body += "    title_prefix: ''\n    status_label_missing: null\n"
		writeResource(t, dir, "resources.yaml", manifestYAML+"---\n"+body)
		cfg, err := loadTestConfiguration(t, dir, catalog)
		require.NoError(t, err)
		s := cfg.Receivers[0].Spec.Settings
		assert.NotContains(t, s.Headers, "Authorization")
		assert.Contains(t, s.Headers, "X-Optional")
		assert.Empty(t, s.Headers["X-Optional"])
		assert.NotContains(t, s.Vars, "status_label_missing")
		assert.Contains(t, s.Vars, "title_prefix")
	})

	t.Run("rejects unknown or incompatible presets and missing required variables", func(t *testing.T) {
		t.Parallel()
		for _, body := range []string{
			strings.Replace(slackYAML, "preset: slack-bot", "preset: absent", 1),
			strings.Replace(slackYAML, "type: webhook", "type: email", 1),
			strings.Replace(slackYAML, "channel: C0123456789", "channel: ''", 1),
			strings.Replace(slackYAML, "channel: C0123456789", "channel: null", 1),
			strings.Replace(slackYAML, "vars:\n    channel: C0123456789", "vars: {}", 1),
			strings.Replace(slackYAML, "      authorization:", "      Authorization: other\n      authorization:", 1),
		} {
			dir := t.TempDir()
			writeResource(t, dir, "resources.yaml", manifestYAML+"---\n"+body)
			_, err := loadTestConfiguration(t, dir, catalog)
			require.Error(t, err)
		}
	})
}

func TestCustomPresetReceiver(t *testing.T) {
	t.Parallel()
	custom := t.TempDir()
	writeResource(t, custom, "email/custom/preset.yaml", `name: Custom mail
email:
  host: smtp.example.org
  port: 2525
  tls: starttls
  from: echo@example.org
  to: [ops@example.org]
vars:
  flag:
    type: boolean
    default: 'true'
  number:
    type: number
    default: '10'
`)
	writeResource(t, custom, "email/custom/title.tmpl", "{{ .SignalTitle }}")
	writeResource(t, custom, "email/custom/body.tmpl", "{{ .Vars.flag }} {{ .Vars.number }}")
	catalog, err := presets.Load([]string{custom})
	require.NoError(t, err)
	const resource = `version: 1
kind: Receiver
metadata:
  name: mail
  scope: global
spec:
  type: email
  preset: custom
  settings:
    host: relay.example.org
    port: 0
  vars:
    flag: 'false'
    number: '0'
`
	dir := t.TempDir()
	writeResource(t, dir, "resources.yaml", manifestYAML+"---\n"+resource)
	// Resolve independently of SMTP validation to verify explicit zero survives merging.
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, root.Close()) })
	reader := snapshotReader{root: root, catalog: catalog}
	cfg, err := reader.readDirectory()
	require.NoError(t, err)
	s := cfg.Receivers[0].Spec.Settings
	assert.Zero(t, s.Port)
	assert.Equal(t, "relay.example.org", s.Host)
	assert.Equal(t, "starttls", s.TLS)
	assert.Equal(t, "echo@example.org", s.From)
	assert.Equal(t, []string{"ops@example.org"}, s.To)
	assert.Equal(t, map[string]string{"flag": "false", "number": "0"}, s.Vars)
	require.NotNil(t, s.PresetMetadata)
	assert.Equal(t, signal.VariableBoolean, s.PresetMetadata.Vars["flag"].Type)

	writeResource(t, dir, "resources.yaml", manifestYAML+"---\n"+strings.Replace(resource, "port: 0", "port: 2526", 1))
	cfg, err = loadTestConfiguration(t, dir, catalog)
	require.NoError(t, err)
	assert.Equal(t, 2526, cfg.Receivers[0].Spec.Settings.Port)
}

func TestTemplateSources(t *testing.T) {
	t.Parallel()
	catalog, err := presets.Load(nil)
	require.NoError(t, err)
	t.Run("override title from a file while inheriting body", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "configuration.yaml", manifestYAML)
		writeResource(t, dir, "receivers/slack.yaml", slackYAML+"  templates:\n    title:\n      file: templates/title.yaml\n")
		writeResource(t, dir, "templates/title.yaml", "{{ .SignalTitle }} custom")
		cfg, err := loadTestConfiguration(t, dir, catalog)
		require.NoError(t, err)
		assert.Equal(t, "{{ .SignalTitle }} custom", cfg.Receivers[0].Spec.Settings.Title)
		for _, p := range catalog["webhook"] {
			if p.ID == "slack-bot" {
				assert.Equal(t, p.Body, cfg.Receivers[0].Spec.Settings.Body)
			}
		}
	})
	t.Run("override body inline and reset title to built-in default", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "resources.yaml", manifestYAML+"---\n"+slackYAML+`  templates:
    title:
      inline: ''
    body:
      inline: '{"text": {{ .Title | json }}}'
`)
		cfg, err := loadTestConfiguration(t, dir, catalog)
		require.NoError(t, err)
		assert.Equal(t, presets.Title, cfg.Receivers[0].Spec.Settings.Title)
		assert.Equal(t, `{"text": {{ .Title | json }}}`, cfg.Receivers[0].Spec.Settings.Body)
	})
	t.Run("rejects conflicting, missing, unsafe or invalid template sources", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		outside := t.TempDir()
		writeResource(t, outside, "outside.tmpl", "{{ .Title }}")
		writeResource(t, dir, "templates/invalid.tmpl", "{{")
		writeResource(t, dir, "templates/large.tmpl", strings.Repeat("a", maxTemplateBytes+1))
		require.NoError(t, os.Symlink(filepath.Join(outside, "outside.tmpl"), filepath.Join(dir, "templates/escape.tmpl")))
		for _, source := range []string{
			"      inline: '{{'\n", "      inline: ''\n      file: templates/invalid.tmpl\n",
			"      inline: null\n      file: templates/invalid.tmpl\n", "      file: null\n",
			"      file: templates/missing.tmpl\n", "      file: /tmp/template.tmpl\n", "      file: templates/../invalid.tmpl\n",
			"      file: templates/escape.tmpl\n", "      file: templates/invalid.tmpl\n", "      file: templates/large.tmpl\n",
			"      file: https://example.org/template.tmpl\n", "      file: resources.yaml\n",
		} {
			writeResource(t, dir, "resources.yaml", manifestYAML+"---\n"+slackYAML+"  templates:\n    title:\n"+source)
			_, err := loadTestConfiguration(t, dir, catalog)
			require.Error(t, err, source)
		}
	})
	t.Run("pinned projection supplies both resource and template even after swap", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		body := slackYAML + "  templates:\n    title:\n      file: templates/title.tmpl\n"
		writeResource(t, dir, "..old/resources.yaml", manifestYAML+"---\n"+body)
		writeResource(t, dir, "..old/templates/title.tmpl", "Old {{ .SignalTitle }}")
		writeResource(t, dir, "..new/resources.yaml", strings.Replace(manifestYAML, "revision: 1", "revision: 2", 1)+"---\n"+body)
		writeResource(t, dir, "..new/templates/title.tmpl", "New {{ .SignalTitle }}")
		require.NoError(t, os.Symlink("..old", filepath.Join(dir, "..data")))
		root, err := os.OpenRoot(dir)
		require.NoError(t, err)
		defer root.Close() //nolint:errcheck
		pinned, err := projectedSnapshot(root)
		require.NoError(t, err)
		require.NotNil(t, pinned)
		defer pinned.Close() //nolint:errcheck
		require.NoError(t, os.Symlink("..new", filepath.Join(dir, "..next")))
		require.NoError(t, os.Rename(filepath.Join(dir, "..next"), filepath.Join(dir, "..data")))
		reader := snapshotReader{root: pinned, catalog: catalog}
		old, err := reader.readDirectory()
		require.NoError(t, err)
		assert.Equal(t, int64(1), old.Revision)
		assert.Equal(t, "Old {{ .SignalTitle }}", old.Receivers[0].Spec.Settings.Title)
		next, err := loadTestConfiguration(t, dir, catalog)
		require.NoError(t, err)
		assert.Equal(t, int64(2), next.Revision)
		assert.Equal(t, "New {{ .SignalTitle }}", next.Receivers[0].Spec.Settings.Title)
		oldJSON, err := json.Marshal(old.Receivers[0].Spec)
		require.NoError(t, err)
		newJSON, err := json.Marshal(next.Receivers[0].Spec)
		require.NoError(t, err)
		assert.NotEqual(t, oldJSON, newJSON)
	})
}

func TestDeploymentConfigurationExample(t *testing.T) {
	t.Parallel()
	catalog, err := presets.Load(nil)
	require.NoError(t, err)
	cfg, err := loadTestConfiguration(t, filepath.Join("..", "..", "deploy", "configuration"), catalog)
	require.NoError(t, err)
	assert.Len(t, cfg.Groups, 1)
	assert.Len(t, cfg.Secrets, 2)
	assert.Len(t, cfg.Receivers, 3)
	assert.Len(t, cfg.Signals, 3)
}
