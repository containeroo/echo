package postgres

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/internal/configuration"
	"github.com/containeroo/echo/internal/notification"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/protocol"
)

func TestConfigurationReloadDuringExecution(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	directory := t.TempDir()
	initial := loadExecutionConfiguration(t, directory, 1, "Backup", "1h", "20m", "5m", "10m")
	_, err := s.ReconcileConfiguration(t.Context(), initial)
	require.NoError(t, err)
	groups, err := s.Groups(t.Context(), "admin")
	require.NoError(t, err)
	require.Len(t, groups, 1)
	ctx, cancel := context.WithTimeout(scoped(t, "admin", groups[0].ID), 15*time.Second)
	defer cancel()
	records, err := s.Signals(ctx)
	require.NoError(t, err)
	require.Len(t, records, 1)
	record := records[0]
	require.Len(t, record.Receivers, 1)

	reportRun(t, s, ctx, record.PingAlias, "", "start", runA)
	require.NoError(t, s.SetSignalReceiverEnabled(ctx, record.ID, record.Receivers[0], false))
	before, err := s.Signal(ctx, record.ID)
	require.NoError(t, err)
	history, err := s.ExecutionHistory(ctx, record.ID, "24h")
	require.NoError(t, err)
	require.Len(t, history.Runs, 1)
	original := history.Runs[0]
	require.Equal(t, signal.RunRunning, original.Outcome)

	next := loadExecutionConfiguration(t, directory, 2, "Renamed backup", "2h", "40m", "15m", "30m")
	progress := protocol.RunReport{ID: runA, Action: protocol.RunProgress, ProgressMessage: "Uploading backup"}
	start := make(chan struct{})
	reloaded := make(chan error, 1)
	reported := make(chan error, 1)
	go func() {
		<-start
		_, err := s.ReconcileConfiguration(ctx, next)
		reloaded <- err
	}()
	go func() {
		<-start
		reported <- s.ReportExecution(ctx, record.PingAlias, "", progress)
	}()
	close(start)
	// Both operations must complete, regardless of which acquires the signal lock first.
	reloadErr, reportErr := <-reloaded, <-reported
	require.NoError(t, reloadErr)
	require.NoError(t, reportErr)

	after, err := s.Signal(ctx, record.ID)
	require.NoError(t, err)
	assert.Equal(t, "Renamed backup", after.Title)
	assert.Equal(t, before.ID, after.ID)
	assert.Equal(t, before.PingPath(), after.PingPath())
	assert.Equal(t, before.NextExpected, after.NextExpected)
	assert.Equal(t, before.Status, after.Status)
	assert.Equal(t, before.LastPing, after.LastPing)
	assert.Equal(t, before.DisabledReceivers, after.DisabledReceivers)
	assert.Equal(t, int64(1), after.RunningCount)

	// An active execution retains all of its limits even when a progress report races the reload.
	history, err = s.ExecutionHistory(ctx, record.ID, "24h")
	require.NoError(t, err)
	require.Len(t, history.Runs, 1)
	active := history.Runs[0]
	assert.Equal(t, original.ID, active.ID)
	assert.Equal(t, original.StartedAt, active.StartedAt)
	assert.Equal(t, original.Deadline, active.Deadline)
	assert.Equal(t, original.WarningDeadline, active.WarningDeadline)
	assert.Equal(t, signal.RunRunning, active.Outcome)
	assert.Equal(t, "Uploading backup", active.ProgressMessage)
	require.NotNil(t, active.LastHeartbeatAt)
	require.NotNil(t, active.LastProgressAt)
	require.NotNil(t, active.HeartbeatDeadline)
	require.NotNil(t, active.ProgressDeadline)
	assert.Equal(t, 5*time.Minute, active.HeartbeatDeadline.Sub(*active.LastHeartbeatAt))
	assert.Equal(t, 10*time.Minute, active.ProgressDeadline.Sub(*active.LastProgressAt))

	reportRun(t, s, ctx, record.ID, "", "0", runA)
	reportRun(t, s, ctx, record.ID, "", "start", runB)
	history, err = s.ExecutionHistory(ctx, record.ID, "24h")
	require.NoError(t, err)
	require.Len(t, history.Runs, 2)
	newRun, completed := history.Runs[0], history.Runs[1]
	assert.Equal(t, runA, completed.RunID)
	assert.Equal(t, signal.RunSucceeded, completed.Outcome)
	assert.Equal(t, runB, newRun.RunID)
	assert.Equal(t, signal.RunRunning, newRun.Outcome)
	require.NotNil(t, newRun.StartedAt)
	require.NotNil(t, newRun.Deadline)
	require.NotNil(t, newRun.WarningDeadline)
	require.NotNil(t, newRun.HeartbeatDeadline)
	require.NotNil(t, newRun.ProgressDeadline)
	assert.Equal(t, 2*time.Hour, newRun.Deadline.Sub(*newRun.StartedAt))
	assert.Equal(t, 40*time.Minute, newRun.WarningDeadline.Sub(*newRun.StartedAt))
	assert.Equal(t, 15*time.Minute, newRun.HeartbeatDeadline.Sub(*newRun.StartedAt))
	assert.Equal(t, 30*time.Minute, newRun.ProgressDeadline.Sub(*newRun.StartedAt))
}

// loadExecutionConfiguration writes and loads a complete declarative snapshot through the real YAML loader.
func loadExecutionConfiguration(t *testing.T, directory string, revision int, title, runtime, warning, heartbeat, progress string) configuration.Configuration {
	t.Helper()
	body := fmt.Sprintf(`version: 1
kind: Group
metadata:
  name: infra
spec:
  title: Infrastructure
---
version: 1
kind: Receiver
metadata:
  name: operations
  group: infra
spec:
  title: Operations
  type: webhook
  settings:
    url: http://example.invalid/webhook
    method: POST
---
version: 1
kind: Signal
metadata:
  name: backup
  group: infra
  revision: %d
spec:
  title: %q
  ping-alias: backup
  start-immediately: true
  schedule:
    cron: "0 2 * * *"
    timezone: UTC
    grace-period: 5m
  execution:
    max-runtime: %s
    runtime-warning: %s
    heartbeat-timeout: %s
    progress-timeout: %s
  receivers:
    - operations
`, revision, title, runtime, warning, heartbeat, progress)
	require.NoError(t, os.WriteFile(filepath.Join(directory, "resources.yaml"), []byte(body), 0600))
	cfg, err := configuration.Load(directory, nil, signal.New(nil, notification.Validate, nil, testIconCatalog(t)).ValidateReceiverInput)
	require.NoError(t, err)
	return cfg
}
