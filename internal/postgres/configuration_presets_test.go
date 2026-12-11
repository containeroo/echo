package postgres

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/configuration"
	"github.com/containeroo/echo/internal/notification"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/signal"
	presets "github.com/containeroo/echo/templates"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeclarativeResolvedRevision(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	directory, custom := t.TempDir(), t.TempDir()
	groupID := createGroup(t, s, "Original group")
	ctx := scoped(t, "admin", groupID)
	require.NoError(t, s.CreateSecret(ctx, secret.Input{Name: "hook", Source: secret.Encrypted, Value: "original"}))
	receiver := createReceiver(t, s, ctx, signal.Receiver{
		Name:     "Original receiver",
		Kind:     signal.ReceiverWebhook,
		Settings: signal.ReceiverSettings{URL: "${hook}"},
	})
	record := createSignal(t, s, ctx, signal.Record{
		Title:             "Original signal",
		Schedule:          signal.Schedule{ExpectedEvery: time.Hour},
		Receivers:         []string{receiver.ID},
		DisabledReceivers: []string{receiver.ID},
	})
	require.NoError(t, s.Ping(ctx, record.ID, ""))
	before, err := s.Signal(ctx, record.ID)
	require.NoError(t, err)

	writeConfigurationFixture(t, custom, "webhook/default/title.tmpl", "{{ .SignalTitle }}")
	writeConfigurationFixture(t, custom, "webhook/default/body.tmpl", `{"text": {{ .Title | json }}}`)
	writeConfigurationPreset(t, custom, "first", "Custom preset")
	writeConfigurationFixture(t, directory, "templates/title.tmpl", "First {{ .SignalTitle }}")
	writeConfigurationFixture(t, directory, "resources.yaml", adoptionConfiguration(1, groupID, receiver.ID, record.ID, "${hook}"))
	validator := signal.New(nil, notification.Validate, nil, testIconCatalog(t))
	load := func() (configuration.Configuration, error) {
		catalog, err := presets.Load([]string{custom})
		if err != nil {
			return configuration.Configuration{}, err
		}
		return configuration.Load(directory, catalog, validator.ValidateReceiverInput)
	}
	cfg, err := load()
	require.NoError(t, err)
	result, err := s.ReconcileConfiguration(ctx, cfg)
	require.NoError(t, err)
	assert.Equal(t, 4, result.Updated)
	assert.Zero(t, result.Created)
	saved, err := s.Receiver(ctx, receiver.ID)
	require.NoError(t, err)
	assert.Equal(t, "First {{ .SignalTitle }}", saved.Settings.Title)
	assert.Equal(t, "first", saved.Settings.Vars["prefix"])
	require.NotNil(t, saved.Settings.PresetMetadata)
	assert.Equal(t, "Custom preset", saved.Settings.PresetMetadata.Name)
	assert.Equal(t, "${hook}", saved.Settings.URL)

	same, err := load()
	require.NoError(t, err)
	result, err = s.ReconcileConfiguration(ctx, same)
	require.NoError(t, err)
	assert.Equal(t, 4, result.Unchanged)

	writeConfigurationFixture(t, directory, "templates/title.tmpl", "Second {{ .SignalTitle }}")
	changed, err := load()
	require.NoError(t, err)
	_, err = s.ReconcileConfiguration(ctx, changed)
	require.ErrorContains(t, err, "increasing its revision")

	writeConfigurationFixture(t, directory, "resources.yaml", adoptionConfiguration(2, groupID, receiver.ID, record.ID, "${hook}"))
	changed, err = load()
	require.NoError(t, err)
	result, err = s.ReconcileConfiguration(ctx, changed)
	require.NoError(t, err)
	assert.Equal(t, 1, result.Updated)

	writeConfigurationPreset(t, custom, "second", "Changed metadata")
	changed, err = load()
	require.NoError(t, err)
	_, err = s.ReconcileConfiguration(ctx, changed)
	require.ErrorContains(t, err, "increasing its revision")
	writeConfigurationFixture(t, directory, "resources.yaml", adoptionConfiguration(3, groupID, receiver.ID, record.ID, "${hook}"))
	changed, err = load()
	require.NoError(t, err)
	result, err = s.ReconcileConfiguration(ctx, changed)
	require.NoError(t, err)
	assert.Equal(t, 1, result.Updated)

	// Invalid template content is rejected before reconciliation; unknown secret dependencies roll back the transaction.
	writeConfigurationFixture(t, directory, "resources.yaml", adoptionConfiguration(4, groupID, receiver.ID, record.ID, "${missing}"))
	writeConfigurationFixture(t, directory, "templates/title.tmpl", "{{")
	_, err = load()
	require.Error(t, err)
	writeConfigurationFixture(t, directory, "templates/title.tmpl", "Third {{ .SignalTitle }}")
	changed, err = load()
	require.NoError(t, err)
	_, err = s.ReconcileConfiguration(ctx, changed)
	require.Error(t, err)
	saved, err = s.Receiver(ctx, receiver.ID)
	require.NoError(t, err)
	assert.Equal(t, "Second {{ .SignalTitle }}", saved.Settings.Title)
	assert.Equal(t, "second", saved.Settings.Vars["prefix"])
	assert.Equal(t, "${hook}", saved.Settings.URL)
	require.NotNil(t, saved.Settings.PresetMetadata)
	assert.Equal(t, "Changed metadata", saved.Settings.PresetMetadata.Name)
	after, err := s.Signal(ctx, record.ID)
	require.NoError(t, err)
	assert.Equal(t, before.ID, after.ID)
	assert.Equal(t, before.LastPing, after.LastPing)
	assert.Equal(t, before.NextExpected, after.NextExpected)
	assert.Equal(t, before.DisabledReceivers, after.DisabledReceivers)

	// The rejected revision remains available for a corrected snapshot.
	writeConfigurationFixture(t, directory, "resources.yaml", adoptionConfiguration(4, groupID, receiver.ID, record.ID, "${hook}"))
	changed, err = load()
	require.NoError(t, err)
	_, err = s.ReconcileConfiguration(ctx, changed)
	require.NoError(t, err)
}

// writeConfigurationFixture creates a resource or preset file beneath its test directory.
func writeConfigurationFixture(t *testing.T, directory, name, content string) {
	t.Helper()
	file := filepath.Join(directory, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(file), 0700))
	require.NoError(t, os.WriteFile(file, []byte(content), 0600))
}

// writeConfigurationPreset overrides the built-in generic webhook with deployment defaults.
func writeConfigurationPreset(t *testing.T, directory, prefix, name string) {
	t.Helper()
	writeConfigurationFixture(t, directory, "webhook/default/preset.yaml", fmt.Sprintf(`name: %q
webhook:
  method: POST
  headers:
    Content-Type: application/json
vars:
  prefix:
    default: %q
`, name, prefix))
}

// adoptionConfiguration describes all existing resources through the new metadata envelope.
func adoptionConfiguration(revision int, groupID, receiverID, signalID, url string) string {
	return fmt.Sprintf(`version: 1
kind: Configuration
revision: %d
---
version: 1
kind: Group
metadata:
  name: infra
  adopt-id: %s
spec:
  title: Infrastructure
---
version: 1
kind: Secret
metadata:
  name: hook
  group: infra
  adopt: true
spec:
  source: env
  binding: ECHO__SECRET_HOOK
---
version: 1
kind: Receiver
metadata:
  name: operations
  group: infra
  adopt-id: %s
spec:
  type: webhook
  preset: default
  settings:
    url: %q
  templates:
    title:
      file: templates/title.tmpl
---
version: 1
kind: Signal
metadata:
  name: backup
  group: infra
  adopt-id: %s
spec:
  schedule:
    every: 1h
  receivers: [operations]
`, revision, groupID, receiverID, url, signalID)
}
