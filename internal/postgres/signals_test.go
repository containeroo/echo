package postgres

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPingAliasUniqueness(t *testing.T) {
	t.Parallel()

	t.Run("custom name is unique across groups", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		a := scoped(t, "admin", createGroup(t, s, "A"))
		b := scoped(t, "admin", createGroup(t, s, "B"))
		m := signal.SaveRequest{
			Title:         "Backup",
			PingAlias:     "backup",
			ExpectedEvery: time.Hour,
		}
		createSignal(t, s, a, m)
		_, err := s.SaveSignal(b, m)
		require.ErrorIs(t, err, signal.ErrInvalid)
		assert.ErrorContains(t, err, "already in use")
	})
}

func TestSignalMetadata(t *testing.T) {
	t.Parallel()

	t.Run("create update and clear", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Metadata"))
		m := createSignal(
			t,
			s,
			ctx,
			signal.SaveRequest{
				Title:       "Backup",
				Description: "Daily backup",
				Labels: signal.Labels{
					"environment": "production",
					"service":     "postgresql",
				},
				ExpectedEvery: time.Hour,
			},
		)

		assert.Equal(t, "Daily backup", m.Description)

		expected := signal.Labels{"environment": "production", "service": "postgresql"}
		assert.Equal(t, expected, m.Labels)

		m.Description = "Changed"
		m.Labels = signal.Labels{"environment": "staging"}
		_, writeErr1 := s.SaveSignal(ctx, replacementRequest(m))
		require.NoError(t, writeErr1)

		rows, err := s.Signals(ctx)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		assert.Equal(t, m.ID, rows[0].ID)
		assert.Equal(t, m.Description, rows[0].Description)
		assert.Equal(t, m.Labels, rows[0].Labels)

		m.Description = ""
		m.Labels = nil
		_, writeErr2 := s.SaveSignal(ctx, replacementRequest(m))
		require.NoError(t, writeErr2)

		rows, err = s.Signals(ctx)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		assert.Empty(t, rows[0].Description)
		assert.Equal(t, signal.Labels{}, rows[0].Labels)
	})
}

func TestSignalLookup(t *testing.T) {
	t.Parallel()

	s := testStore(t)
	a := createGroup(t, s, "A")
	b := createGroup(t, s, "B")
	ctx := scoped(t, "admin", a)
	receiver := createReceiver(t, s, ctx, signal.Receiver{Name: "Email", Kind: signal.ReceiverEmail})
	first := createSignal(t, s, ctx, signal.SaveRequest{
		Title:             "Backup",
		ExpectedEvery:     time.Hour,
		Receivers:         []string{receiver.ID},
		DisabledReceivers: []string{receiver.ID},
	})
	createSignal(t, s, ctx, signal.SaveRequest{Title: "Other", ExpectedEvery: time.Hour})

	t.Run("reads one record with complete assignment metadata", func(t *testing.T) {
		record, err := s.Signal(ctx, first.ID)
		require.NoError(t, err)
		assert.Equal(t, first.ID, record.ID)
		assert.Equal(t, []string{receiver.ID}, record.Receivers)
		assert.Equal(t, []string{receiver.ID}, record.DisabledReceivers)
		assert.Equal(t, []signal.ReceiverBadge{{
			ID:       receiver.ID,
			Name:     "Email",
			Kind:     signal.ReceiverEmail,
			Disabled: true,
		}}, record.ReceiverBadges)
	})

	t.Run("does not read across group boundaries", func(t *testing.T) {
		_, err := s.Signal(scoped(t, "admin", b), first.ID)
		require.ErrorIs(t, err, signal.ErrUnknown)
	})

	t.Run("empty and unknown identifiers do not select a list", func(t *testing.T) {
		_, err := s.Signal(ctx, "")
		require.ErrorIs(t, err, signal.ErrUnknown)
		_, err = s.Signal(ctx, "missing")
		require.ErrorIs(t, err, signal.ErrUnknown)
	})

	t.Run("viewer may read metadata but not edit", func(t *testing.T) {
		require.NoError(t, s.CreateLocalUser(t.Context(), "viewer", "hash"))
		require.NoError(t, s.SetMembership(t.Context(), "admin", a, "viewer", group.Viewer))
		viewer := scoped(t, "viewer", a)
		record, err := s.Signal(viewer, first.ID)
		require.NoError(t, err)
		assert.False(t, record.CanEdit)
		metadata, err := s.ReceiverMetadata(viewer, receiver.ID)
		require.NoError(t, err)
		assert.Equal(t, receiver.ID, metadata.ID)
		assert.False(t, metadata.CanEdit)
		_, err = s.ReceiverMetadata(scoped(t, "admin", b), receiver.ID)
		require.ErrorIs(t, err, signal.ErrUnknown)
	})
}

func TestSaveSignalRejectsInvalidSettingsBeforeOpeningTransaction(t *testing.T) {
	t.Parallel()

	store := &Store{}
	_, err := store.SaveSignal(t.Context(), signal.SaveRequest{Title: "Backup", PingAlias: "invalid alias", ExpectedEvery: time.Hour})
	var field *signal.FieldError
	require.ErrorAs(t, err, &field)
	assert.Equal(t, "ping_alias", field.Field)
}
