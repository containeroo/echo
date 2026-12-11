package configuration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// manifestYAML defines the manifest document used by the loader tests.
const manifestYAML = "version: 1\nkind: Configuration\nrevision: 1\n"

// groupYAML defines the group document used by the loader tests.
const groupYAML = "version: 1\nkind: Group\nname: infra\nspec:\n  name: Infrastructure\n"

// receiverYAML defines the receiver document used by the loader tests.
const receiverYAML = `version: 1
kind: Receiver
name: operations
scope: global
spec:
  name: Operations
  kind: webhook
  settings:
    url: https://example.org/notify
    method: POST
    signing-key: ${signing-key}
    headers:
      Authorization: Bearer ${token}
    body: |
      {"text": {{ .Title | json }}}
    response:
      json:
        pointer: /ok
        equals: true
`

// signalYAML defines the signal document used by the loader tests.
const signalYAML = `version: 1
kind: Signal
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

func TestLoad(t *testing.T) {
	t.Parallel()
	t.Run("loads recursive files and multiple documents independently of order", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "a/signals.yml", signalYAML)
		writeResource(t, dir, "b/receivers.yaml", receiverYAML)
		writeResource(t, dir, "z/groups.yaml", manifestYAML+"---\n"+groupYAML)
		writeResource(t, dir, "README.txt", "not YAML")
		writeResource(t, dir, ".ignored/broken.yaml", "broken")
		cfg, err := Load(dir)
		require.NoError(t, err)
		require.Len(t, cfg.Groups, 1)
		require.Len(t, cfg.Receivers, 1)
		require.Len(t, cfg.Signals, 1)
		assert.Equal(t, int64(1), cfg.Revision)
		assert.Equal(t, "${signing-key}", cfg.Receivers[0].Spec.Settings.SigningKey)
		require.NotNil(t, cfg.Receivers[0].Spec.Settings.Response.JSON)
		assert.JSONEq(t, "true", string(cfg.Receivers[0].Spec.Settings.Response.JSON.Equals))
		record, err := cfg.Signals[0].Record()
		require.NoError(t, err)
		assert.Equal(t, 2*time.Hour, record.MaxRuntime)
		assert.Equal(t, 30*time.Minute, record.RuntimeWarning)
		assert.Equal(t, 15*time.Minute, record.GracePeriod)
		assert.True(t, record.SuccessSummaries)
	})
	t.Run("pins a Kubernetes projected volume", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "..old/resources.yaml", manifestYAML+"---\n"+groupYAML)
		writeResource(t, dir, "..new/resources.yaml", strings.Replace(manifestYAML, "revision: 1", "revision: 2", 1)+"---\n"+groupYAML)
		require.NoError(t, os.Symlink("..new", filepath.Join(dir, "..data")))
		require.NoError(t, os.Symlink("..data/resources.yaml", filepath.Join(dir, "resources.yaml")))
		cfg, err := Load(dir)
		require.NoError(t, err)
		assert.Equal(t, int64(2), cfg.Revision)
		require.Len(t, cfg.Groups, 1)
	})
	t.Run("rejects out-of-root YAML symlinks", func(t *testing.T) {
		t.Parallel()
		dir, outside := t.TempDir(), t.TempDir()
		writeResource(t, outside, "outside.yaml", manifestYAML)
		require.NoError(t, os.Symlink(filepath.Join(outside, "outside.yaml"), filepath.Join(dir, "outside.yaml")))
		_, err := Load(dir)
		require.ErrorContains(t, err, "outside.yaml")
	})
	t.Run("requires a manifest", func(t *testing.T) {
		t.Parallel()
		_, err := Load(t.TempDir())
		require.ErrorContains(t, err, "manifest")
	})
	t.Run("rejects duplicate resource identities across files", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "a.yaml", manifestYAML+"---\n"+groupYAML)
		writeResource(t, dir, "b.yaml", groupYAML)
		_, err := Load(dir)
		require.ErrorContains(t, err, "duplicate group")
	})
	t.Run("rejects unknown nested fields without logging values", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "resources.yaml", manifestYAML+"---\n"+groupYAML+"  typo: very-private-value\n")
		_, err := Load(dir)
		require.ErrorContains(t, err, "document 2")
		assert.NotContains(t, err.Error(), "very-private-value")
	})
	t.Run("rejects duplicate keys", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "resources.yaml", manifestYAML+"---\n"+groupYAML+"  name: Other\n")
		_, err := Load(dir)
		require.ErrorContains(t, err, "document 2")
	})
	t.Run("rejects unknown receiver references", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "resources.yaml", manifestYAML+"---\n"+groupYAML+"---\n"+signalYAML)
		_, err := Load(dir)
		require.ErrorContains(t, err, "unknown or duplicate receiver reference")
	})
	t.Run("rejects invalid execution limits", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "resources.yaml", manifestYAML+"---\n"+groupYAML+"---\n"+receiverYAML+"---\n"+strings.Replace(signalYAML, "runtime-warning: 30m", "runtime-warning: 3h", 1))
		_, err := Load(dir)
		require.ErrorContains(t, err, "Runtime warning")
	})
	t.Run("accepts an ordinary environment binding", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeResource(t, dir, "resources.yaml", manifestYAML+`---
version: 1
kind: Secret
name: token
scope: global
spec:
  source: env
  binding: WEBHOOK_TOKEN
`)

		cfg, err := Load(dir)
		require.NoError(t, err)
		require.Len(t, cfg.Secrets, 1)
		assert.Equal(t, "WEBHOOK_TOKEN", cfg.Secrets[0].Spec.Binding)
	})

	t.Run("rejects protected environment bindings", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeResource(t, dir, "resources.yaml", manifestYAML+`---
version: 1
kind: Secret
name: token
scope: global
spec:
  source: env
  binding: ECHO__DATABASE_URL
`)

		_, err := Load(dir)
		require.ErrorContains(t, err, "invalid secret binding")
	})

	t.Run("rejects plaintext secret sources", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeResource(t, dir, "resources.yaml", manifestYAML+`---
version: 1
kind: Secret
name: token
scope: global
spec:
  source: encrypted
  binding: private
`)
		_, err := Load(dir)
		require.ErrorContains(t, err, "invalid secret binding")
	})
}

func TestPingTokenBinding(t *testing.T) {
	t.Setenv("BACKUP_PING_TOKEN", strings.Repeat("a", 32))
	dir := t.TempDir()
	writeResource(t, dir, "resources.yaml", manifestYAML+"---\n"+groupYAML+"---\n"+receiverYAML+"---\n"+signalYAML+`  ping-token:
    source: env
    binding: BACKUP_PING_TOKEN
`)
	cfg, err := Load(dir)
	require.NoError(t, err)

	// A rotation after loading takes effect on the next reload.
	t.Setenv("BACKUP_PING_TOKEN", "")
	require.NoError(t, cfg.Validate())
	record, err := cfg.Signals[0].Record()
	require.NoError(t, err)
	assert.True(t, record.Secure)
	assert.Len(t, record.PingTokenHash, 32)
	assert.NotEqual(t, []byte(strings.Repeat("a", 32)), record.PingTokenHash)

	_, err = Load(dir)
	require.ErrorContains(t, err, "ping token must resolve")
}
