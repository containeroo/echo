package postgres

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/configuration"
	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// resourceConfiguration builds a revision containing one resource of each kind.
func resourceConfiguration(revision int64) configuration.Configuration {
	return configuration.Configuration{
		Revision: revision,
		Groups: []configuration.Group{{
			Identity: configuration.Identity{Name: "infra"},
			Spec:     configuration.GroupSpec{Name: "Infrastructure"},
		}},
		Secrets: []configuration.Secret{{
			Identity: configuration.Identity{Name: "hook", Group: "infra"},
			Spec:     configuration.Binding{Source: secret.Environment, Binding: "ECHO__SECRET__HOOK"},
		}},
		Receivers: []configuration.Receiver{{
			Identity: configuration.Identity{Name: "operations", Group: "infra"},
			Spec: configuration.ReceiverSpec{
				Name: "Operations", Kind: signal.ReceiverWebhook,
				Settings: signal.ReceiverSettings{URL: "${hook}", Method: "POST", Body: `{"text": {{ .Title | json }}}`},
			},
		}},
		Signals: []configuration.Signal{{
			Identity: configuration.Identity{Name: "backup", Group: "infra"},
			Spec: configuration.SignalSpec{
				Title: "Backup", PingAlias: "backup", StartImmediately: true,
				Schedule:  configuration.Schedule{Every: "1h", GracePeriod: "5m"},
				Receivers: []string{"operations"},
			},
		}},
	}
}

func TestReconcileConfiguration(t *testing.T) {
	t.Parallel()
	t.Run("creates and updates resources without resetting monitoring or mute state", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		cfg := resourceConfiguration(1)
		result, err := s.ReconcileConfiguration(t.Context(), cfg)
		require.NoError(t, err)
		assert.Equal(t, 4, result.Created)
		groups, err := s.Groups(t.Context(), "admin")
		require.NoError(t, err)
		require.Len(t, groups, 1)
		g := groups[0]
		assert.True(t, g.Managed)
		ctx := scoped(t, "admin", g.ID)
		signals, err := s.Signals(ctx)
		require.NoError(t, err)
		require.Len(t, signals, 1)
		before := signals[0]
		require.Len(t, before.Receivers, 1)
		assert.True(t, before.Managed)
		require.NoError(t, s.Ping(t.Context(), before.ID, ""))
		require.NoError(t, s.SetSignalReceiverEnabled(ctx, before.ID, before.Receivers[0], false))
		before, err = s.Signal(ctx, before.ID)
		require.NoError(t, err)
		result, err = s.ReconcileConfiguration(t.Context(), cfg)
		require.NoError(t, err)
		assert.Equal(t, 4, result.Unchanged)
		next := resourceConfiguration(2)
		next.Signals[0].Spec.Title = "Renamed backup"
		result, err = s.ReconcileConfiguration(t.Context(), next)
		require.NoError(t, err)
		assert.Equal(t, 1, result.Updated)
		assert.Equal(t, 3, result.Unchanged)
		after, err := s.Signal(ctx, before.ID)
		require.NoError(t, err)
		assert.Equal(t, "Renamed backup", after.Title)
		assert.Equal(t, before.LastPing, after.LastPing)
		assert.Equal(t, before.NextExpected, after.NextExpected)
		assert.Equal(t, before.DisabledReceivers, after.DisabledReceivers)
		assert.Equal(t, before.ID, after.ID)
		assert.Equal(t, before.PingPath(), after.PingPath())
		assert.Equal(t, before.Slug, after.Slug)
		// Configuration-managed resources cannot be edited or deleted through ordinary mutations.
		_, err = s.SaveSignal(ctx, after)
		require.ErrorIs(t, err, group.ErrManaged)
		require.ErrorIs(t, s.DeleteSignal(ctx, after.ID), group.ErrManaged)
		require.ErrorIs(t, s.DeleteReceiver(ctx, after.Receivers[0]), group.ErrManaged)
		r, err := s.Receiver(ctx, after.Receivers[0])
		require.NoError(t, err)
		assert.True(t, r.Managed)
		_, err = s.SaveReceiver(ctx, r)
		require.ErrorIs(t, err, group.ErrManaged)
		entry, err := s.SecretMetadata(ctx, "hook")
		require.NoError(t, err)
		assert.True(t, entry.Managed)
		require.ErrorIs(t, s.RotateSecret(ctx, "hook", "ECHO__SECRET__NEW"), group.ErrManaged)
		require.ErrorIs(t, s.DeleteSecret(ctx, "hook"), group.ErrManaged)
		require.ErrorIs(t, s.RenameGroup(t.Context(), "admin", g.ID, "Changed"), group.ErrManaged)
		require.ErrorIs(t, s.DeleteGroup(t.Context(), "admin", g.ID), group.ErrManaged)
		// Operational controls and independently created resources remain available.
		require.NoError(t, s.PauseSignal(ctx, after.ID, signal.PauseRequest{Mode: signal.PauseManual}))
		require.NoError(t, s.ResumeSignal(ctx, after.ID))
		unmanaged, err := s.SaveSignal(ctx, signal.Record{Title: "Manual", ExpectedEvery: time.Hour})
		require.NoError(t, err)
		require.NoError(t, s.DeleteSignal(ctx, unmanaged))
		// Omission never prunes.
		result, err = s.ReconcileConfiguration(t.Context(), configuration.Configuration{Revision: 3})
		require.NoError(t, err)
		assert.Zero(t, result.Updated)
		after, err = s.Signal(ctx, before.ID)
		require.NoError(t, err)
		assert.True(t, after.Managed)
	})
	t.Run("rejects stale or conflicting revisions", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		_, err := s.ReconcileConfiguration(t.Context(), resourceConfiguration(2))
		require.NoError(t, err)
		_, err = s.ReconcileConfiguration(t.Context(), resourceConfiguration(1))
		require.ErrorContains(t, err, "older")
		changed := resourceConfiguration(2)
		changed.Groups[0].Spec.Name = "Conflicting"
		_, err = s.ReconcileConfiguration(t.Context(), changed)
		require.ErrorContains(t, err, "increasing its revision")
		groups, err := s.Groups(t.Context(), "admin")
		require.NoError(t, err)
		require.Len(t, groups, 1)
		assert.Equal(t, "Infrastructure", groups[0].Name)
	})
	t.Run("rolls back all writes when a receiver references an unknown secret", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		cfg := resourceConfiguration(1)
		cfg.Receivers[0].Spec.Settings.URL = "${unknown}"
		_, err := s.ReconcileConfiguration(t.Context(), cfg)
		require.Error(t, err)
		groups, err := s.Groups(t.Context(), "admin")
		require.NoError(t, err)
		assert.Empty(t, groups)
		// The failed revision was not committed and can be retried after correction.
		result, err := s.ReconcileConfiguration(t.Context(), resourceConfiguration(1))
		require.NoError(t, err)
		assert.Equal(t, 4, result.Created)
	})
	t.Run("group adoption accepts only the immutable UUID", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		id := createGroup(t, s, "Infrastructure")
		cfg := resourceConfiguration(1)
		cfg.Groups[0].AdoptID = "infrastructure"
		_, err := s.ReconcileConfiguration(t.Context(), cfg)
		require.Error(t, err)
		g, err := s.Group(t.Context(), "admin", id)
		require.NoError(t, err)
		assert.False(t, g.Managed)

		cfg.Groups[0].AdoptID = id
		_, err = s.ReconcileConfiguration(t.Context(), cfg)
		require.NoError(t, err)
		g, err = s.Group(t.Context(), "admin", id)
		require.NoError(t, err)
		assert.True(t, g.Managed)
	})
	t.Run("adopts explicitly and refuses silently taking over an existing group", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		id := createGroup(t, s, "Infrastructure")
		cfg := resourceConfiguration(1)
		_, err := s.ReconcileConfiguration(t.Context(), cfg)
		require.Error(t, err)
		cfg.Groups[0].AdoptID = id
		result, err := s.ReconcileConfiguration(t.Context(), cfg)
		require.NoError(t, err)
		assert.Equal(t, 1, result.Updated)
		g, err := s.Group(t.Context(), "admin", id)
		require.NoError(t, err)
		assert.True(t, g.Managed)
	})
}
