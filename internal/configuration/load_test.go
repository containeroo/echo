package configuration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/icon"
	"github.com/containeroo/echo/internal/notification"
	"github.com/containeroo/echo/internal/signal"
	presets "github.com/containeroo/echo/templates"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// groupYAML defines the group document used by the loader tests.
const groupYAML = "version: 1\nkind: Group\nmetadata:\n  name: infra\nspec:\n  title: Infrastructure\n"

// receiverYAML defines the receiver document used by the loader tests.
const receiverYAML = `version: 1
kind: Receiver
metadata:
  name: operations
  scope: global
spec:
  title: Operations
  type: webhook
  settings:
    url: https://example.org/notify
    method: POST
    signing-key: ${signing-key}
    headers:
      Authorization: Bearer ${token}
    response:
      json:
        pointer: /ok
        equals: true
  templates:
    body:
      inline: |
        {"text": {{ .Title | json }}}
`

// signalYAML defines the signal document used by the loader tests.
const signalYAML = `version: 1
kind: Signal
metadata:
  name: backup
  group: infra
spec:
  title: Backup
  ping-alias: backup
  schedule:
    cron: "0 2 * * *"
    timezone: Europe/Zurich
    grace-period: 15m
  execution:
    max-runtime: 2h
    runtime-warning: 30m
    heartbeat-timeout: 2m
    progress-timeout: 10m
    success-summaries: true
  receivers:
    - global.operations
`

// writeResource writes a resource document beneath the test configuration directory.
func writeResource(t *testing.T, directory, name, body string) {
	t.Helper()
	file := filepath.Join(directory, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o700))
	require.NoError(t, os.WriteFile(file, []byte(body), 0o600))
}

// loadTestConfiguration uses the production receiver validator and the supplied preset catalog.
func loadTestConfiguration(t *testing.T, directory string, catalog presets.Catalog) (Configuration, error) {
	t.Helper()
	icons, err := icon.Load("")
	require.NoError(t, err)
	validator := signal.New(nil, notification.Validate, nil, icons)
	return Load(directory, catalog, validator.ValidateReceiverInput)
}

func TestLoad(t *testing.T) {
	t.Parallel()
	t.Run("loads recursive files and multiple documents independently of order", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "a/resources.yml", signalYAML+"---\n"+receiverYAML)
		writeResource(t, dir, "z/groups.yaml", groupYAML)
		writeResource(t, dir, "README.txt", "not YAML")
		writeResource(t, dir, ".ignored/broken.yaml", "broken")
		cfg, err := loadTestConfiguration(t, dir, nil)
		require.NoError(t, err)
		require.Len(t, cfg.Groups, 1)
		require.Len(t, cfg.Receivers, 1)
		require.Len(t, cfg.Signals, 1)
		assert.Nil(t, cfg.Groups[0].Revision)
		assert.Equal(t, "Infrastructure", cfg.Groups[0].Spec.Name)
		assert.Equal(t, "Operations", cfg.Receivers[0].Spec.Name)
		assert.Equal(t, "Backup", cfg.Signals[0].Spec.Title)
		assert.Equal(t, "${signing-key}", cfg.Receivers[0].Spec.Settings.SigningKey)
		require.NotNil(t, cfg.Receivers[0].Spec.Settings.Response.JSON)
		assert.JSONEq(t, "true", string(cfg.Receivers[0].Spec.Settings.Response.JSON.Equals))
		record, err := cfg.Signals[0].SaveRequest()
		require.NoError(t, err)
		assert.Equal(t, 2*time.Hour, record.Limits.MaxRuntime)
		assert.Equal(t, 30*time.Minute, record.Limits.RuntimeWarning)
		assert.Equal(t, 15*time.Minute, record.GracePeriod)
		assert.True(t, record.SuccessSummaries)
	})
	t.Run("pins a Kubernetes projected volume", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "..old/resources.yaml", groupYAML)
		writeResource(t, dir, "..new/resources.yaml", strings.Replace(groupYAML, "name: infra", "name: infra\n  revision: 2", 1))
		require.NoError(t, os.Symlink("..new", filepath.Join(dir, "..data")))
		require.NoError(t, os.Symlink("..data/resources.yaml", filepath.Join(dir, "resources.yaml")))
		cfg, err := loadTestConfiguration(t, dir, nil)
		require.NoError(t, err)
		require.Len(t, cfg.Groups, 1)
		require.NotNil(t, cfg.Groups[0].Revision)
		assert.Equal(t, int64(2), *cfg.Groups[0].Revision)
	})
	t.Run("rejects out-of-root YAML symlinks", func(t *testing.T) {
		t.Parallel()
		dir, outside := t.TempDir(), t.TempDir()
		writeResource(t, outside, "outside.yaml", groupYAML)
		require.NoError(t, os.Symlink(filepath.Join(outside, "outside.yaml"), filepath.Join(dir, "outside.yaml")))
		_, err := loadTestConfiguration(t, dir, nil)
		require.ErrorContains(t, err, "outside.yaml")
	})
	t.Run("accepts an empty directory without pruning", func(t *testing.T) {
		t.Parallel()
		cfg, err := loadTestConfiguration(t, t.TempDir(), nil)
		require.NoError(t, err)
		assert.Empty(t, cfg.Groups)
		assert.Empty(t, cfg.Secrets)
		assert.Empty(t, cfg.Receivers)
		assert.Empty(t, cfg.Signals)
	})
	t.Run("rejects duplicate resource identities across files", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "a.yaml", groupYAML)
		writeResource(t, dir, "b.yaml", groupYAML)
		_, err := loadTestConfiguration(t, dir, nil)
		require.ErrorContains(t, err, "duplicate group")
	})
	t.Run("rejects unknown nested fields without logging values", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "resources.yaml", groupYAML+"  typo: very-private-value\n")
		_, err := loadTestConfiguration(t, dir, nil)
		require.ErrorContains(t, err, "document 1")
		assert.NotContains(t, err.Error(), "very-private-value")
	})
	t.Run("rejects duplicate keys", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "resources.yaml", groupYAML+"  title: Other\n")
		_, err := loadTestConfiguration(t, dir, nil)
		require.ErrorContains(t, err, "document 1")
	})
	t.Run("rejects unknown receiver references", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "resources.yaml", groupYAML+"---\n"+signalYAML)
		_, err := loadTestConfiguration(t, dir, nil)
		require.ErrorContains(t, err, "unknown or duplicate receiver reference")
	})
	t.Run("rejects invalid execution limits", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "resources.yaml", groupYAML+"---\n"+receiverYAML+"---\n"+strings.Replace(signalYAML, "runtime-warning: 30m", "runtime-warning: 3h", 1))
		_, err := loadTestConfiguration(t, dir, nil)
		require.ErrorContains(t, err, "Runtime warning")
	})
	t.Run("accepts an ordinary environment binding", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeResource(t, dir, "resources.yaml", `version: 1
kind: Secret
metadata:
  name: token
  scope: global
spec:
  source: env
  binding: WEBHOOK_TOKEN
`)

		cfg, err := loadTestConfiguration(t, dir, nil)
		require.NoError(t, err)
		require.Len(t, cfg.Secrets, 1)
		assert.Equal(t, "WEBHOOK_TOKEN", cfg.Secrets[0].Spec.Binding)
	})

	t.Run("rejects protected environment bindings", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeResource(t, dir, "resources.yaml", `version: 1
kind: Secret
metadata:
  name: token
  scope: global
spec:
  source: env
  binding: ECHO__DATABASE_URL
`)

		_, err := loadTestConfiguration(t, dir, nil)
		require.ErrorContains(t, err, "invalid secret binding")
	})

	t.Run("rejects plaintext secret sources", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "resources.yaml", `version: 1
kind: Secret
metadata:
  name: token
  scope: global
spec:
  source: encrypted
  binding: private
`)
		_, err := loadTestConfiguration(t, dir, nil)
		require.ErrorContains(t, err, "invalid secret binding")
	})
}

func TestPingTokenBinding(t *testing.T) {
	t.Setenv("BACKUP_PING_TOKEN", strings.Repeat("a", 32))
	dir := t.TempDir()
	writeResource(t, dir, "resources.yaml", groupYAML+"---\n"+receiverYAML+"---\n"+signalYAML+`  ping-token:
    source: env
    binding: BACKUP_PING_TOKEN
`)
	cfg, err := loadTestConfiguration(t, dir, nil)
	require.NoError(t, err)

	// A rotation after loading takes effect on the next reload.
	t.Setenv("BACKUP_PING_TOKEN", "")
	require.NoError(t, cfg.Validate())
	record, err := cfg.Signals[0].SaveRequest()
	require.NoError(t, err)
	assert.True(t, record.Secure)
	assert.Len(t, record.PingTokenHash, 32)
	assert.NotEqual(t, []byte(strings.Repeat("a", 32)), record.PingTokenHash)

	_, err = loadTestConfiguration(t, dir, nil)
	require.ErrorContains(t, err, "ping token must resolve")
}

func TestResourceMetadata(t *testing.T) {
	t.Parallel()
	t.Run("defaults titles without creating a ping alias", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "resources.yaml", `version: 1
kind: Group
metadata:
  name: infra
---
version: 1
kind: Secret
metadata:
  name: token
  group: infra
  adopt: true
spec:
  source: env
  binding: WEBHOOK_TOKEN
---
version: 1
kind: Receiver
metadata:
  name: operations
  group: infra
  adopt-id: 550e8400-e29b-41d4-a716-446655440000
spec:
  type: webhook
  settings:
    url: https://example.org/notify
---
version: 1
kind: Signal
metadata:
  name: backup
  group: infra
  adopt-id: 550e8400-e29b-41d4-a716-446655440001
spec:
  schedule:
    every: 1h
  receivers: [operations]
`)
		cfg, err := loadTestConfiguration(t, dir, nil)
		require.NoError(t, err)
		assert.Equal(t, "infra", cfg.Groups[0].Spec.Name)
		assert.Equal(t, "infra", cfg.Secrets[0].Group)
		assert.True(t, cfg.Secrets[0].Adopt)
		assert.Equal(t, "operations", cfg.Receivers[0].Spec.Name)
		assert.Equal(t, "550e8400-e29b-41d4-a716-446655440000", cfg.Receivers[0].AdoptID)
		assert.Equal(t, "backup", cfg.Signals[0].Spec.Title)
		assert.Empty(t, cfg.Signals[0].Spec.PingAlias)
		assert.Equal(t, "550e8400-e29b-41d4-a716-446655440001", cfg.Signals[0].AdoptID)
	})

	t.Run("rejects explicit invalid titles", func(t *testing.T) {
		t.Parallel()
		for _, resource := range []string{
			strings.Replace(groupYAML, "title: Infrastructure", "title: ''", 1) + "---\n" + receiverYAML + "---\n" + signalYAML,
			groupYAML + "---\n" + strings.Replace(receiverYAML, "title: Operations", "title: ''", 1) + "---\n" + signalYAML,
			groupYAML + "---\n" + receiverYAML + "---\n" + strings.Replace(signalYAML, "title: Backup", "title: ''", 1),
		} {
			dir := t.TempDir()
			writeResource(t, dir, "resources.yaml", resource)
			_, err := loadTestConfiguration(t, dir, nil)
			require.Error(t, err)
		}
	})

	t.Run("rejects ambiguous scope and inappropriate adoption", func(t *testing.T) {
		t.Parallel()
		for _, resource := range []string{
			strings.Replace(groupYAML, "  name: infra", "  name: infra\n  scope: global", 1),
			strings.Replace(groupYAML, "  name: infra", "  name: infra\n  adopt-id: infrastructure", 1),
			strings.Replace(groupYAML, "  name: infra", "  name: infra\n  adopt: true", 1),
			strings.Replace(receiverYAML, "  scope: global", "  scope: global\n  group: infra", 1),
			strings.Replace(signalYAML, "  group: infra", "  scope: global", 1),
			"version: 1\nkind: Secret\nmetadata:\n  name: token\n  scope: global\n  adopt-id: 550e8400-e29b-41d4-a716-446655440000\nspec:\n  source: env\n  binding: TOKEN\n",
			"version: 1\nkind: Secret\nmetadata:\n  name: token\n  group: infra\n  scope: global\nspec:\n  source: env\n  binding: TOKEN\n",
			strings.Replace(groupYAML, "  name: infra", "  name: infra\n  typo: unknown", 1),
			strings.Replace(groupYAML, "  name: infra", "  name: infra\n  name: other", 1),
			"version: 1\nkind: Group\nname: legacy\nspec:\n  title: Legacy\n",
		} {
			dir := t.TempDir()
			writeResource(t, dir, "resources.yaml", resource)
			_, err := loadTestConfiguration(t, dir, nil)
			require.Error(t, err)
		}
	})
}

func TestResourceRevisionMetadata(t *testing.T) {
	t.Parallel()
	t.Run("accepts independently versioned resources", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "groups.yaml", strings.Replace(groupYAML, "name: infra", "name: infra\n  revision: 1", 1))
		writeResource(t, dir, "receivers.yaml", strings.Replace(receiverYAML, "name: operations", "name: operations\n  revision: 2", 1))
		writeResource(t, dir, "signals.yaml", strings.Replace(signalYAML, "name: backup", "name: backup\n  revision: 3", 1))
		writeResource(t, dir, "secrets.yaml", `version: 1
kind: Secret
metadata:
  name: token
  scope: global
  revision: 4
spec:
  source: env
  binding: WEBHOOK_TOKEN
`)
		cfg, err := loadTestConfiguration(t, dir, nil)
		require.NoError(t, err)
		require.NotNil(t, cfg.Groups[0].Revision)
		require.NotNil(t, cfg.Receivers[0].Revision)
		require.NotNil(t, cfg.Signals[0].Revision)
		require.NotNil(t, cfg.Secrets[0].Revision)
		assert.Equal(t, int64(1), *cfg.Groups[0].Revision)
		assert.Equal(t, int64(2), *cfg.Receivers[0].Revision)
		assert.Equal(t, int64(3), *cfg.Signals[0].Revision)
		assert.Equal(t, int64(4), *cfg.Secrets[0].Revision)
	})
	t.Run("null is equivalent to omission", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "groups.yaml", strings.Replace(groupYAML, "name: infra", "name: infra\n  revision: null", 1))
		cfg, err := loadTestConfiguration(t, dir, nil)
		require.NoError(t, err)
		require.Len(t, cfg.Groups, 1)
		assert.Nil(t, cfg.Groups[0].Revision)
	})

	t.Run("accepts largest signed revision", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "groups.yaml", strings.Replace(groupYAML, "name: infra", "name: infra\n  revision: 9223372036854775807", 1))
		cfg, err := loadTestConfiguration(t, dir, nil)
		require.NoError(t, err)
		require.Len(t, cfg.Groups, 1)
		require.NotNil(t, cfg.Groups[0].Revision)
		assert.Equal(t, int64(9223372036854775807), *cfg.Groups[0].Revision)
	})

	t.Run("rejects invalid revisions", func(t *testing.T) {
		t.Parallel()
		for _, value := range []string{"0", "-1", "1.0", "1.5", "1e0", "true", "'1'", "'null'", "invalid", "[]", "{}", "9223372036854775808"} {
			t.Run(value, func(t *testing.T) {
				dir := t.TempDir()
				writeResource(t, dir, "groups.yaml", strings.Replace(groupYAML, "name: infra", "name: infra\n  revision: "+value, 1))
				_, err := loadTestConfiguration(t, dir, nil)
				require.Error(t, err)
			})
		}
	})
	t.Run("rejects obsolete global revision documents", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "configuration.yaml", "version: 1\nkind: Configuration\nrevision: 1\n")
		_, err := loadTestConfiguration(t, dir, nil)
		require.Error(t, err)
	})
}

func TestGroupIcon(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeResource(t, dir, "group.yaml", groupYAML+"  icon: server\n  icon-color: \"#abc123\"\n")
	cfg, err := loadTestConfiguration(t, dir, nil)
	require.NoError(t, err)
	require.Len(t, cfg.Groups, 1)
	assert.Equal(t, "server", cfg.Groups[0].Spec.Icon)
	assert.Equal(t, "#abc123", cfg.Groups[0].Spec.IconColor)
	writeResource(t, dir, "group.yaml", groupYAML+"  icon: slack\n  icon-color: \"#abc123\"\n")
	_, err = loadTestConfiguration(t, dir, nil)
	require.Error(t, err)
}
