package postgres

import (
	"testing"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/icon"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReceiverOwnedIcon(t *testing.T) {
	t.Parallel()
	t.Run("preserves replaces and removes uploaded image atomically", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		groupID := createGroup(t, s, "Icons")
		ctx := scoped(t, "admin", groupID)
		image := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><circle cx="12" cy="12" r="6"/></svg>`)
		receiver := createReceiver(t, s, ctx, signal.Receiver{
			Name:     "Custom",
			Kind:     signal.ReceiverWebhook,
			Icon:     icon.Custom,
			IconData: image,
		})
		assert.Equal(t, icon.Custom, receiver.Icon)
		data, contentType, err := s.ReceiverIcon(ctx, receiver.ID)
		require.NoError(t, err)
		assert.Equal(t, icon.SVGType, contentType)
		assert.Equal(t, image, data)
		saved, err := s.Receiver(ctx, receiver.ID)
		require.NoError(t, err)
		assert.Empty(t, saved.IconData)
		saved.Name = "Renamed"
		_, err = s.SaveReceiver(ctx, saved)
		require.NoError(t, err)
		retained, _, err := s.ReceiverIcon(ctx, receiver.ID)
		require.NoError(t, err)
		assert.Equal(t, data, retained)
		saved.IconData = []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><circle r="3"/></svg>`)
		_, err = s.SaveReceiver(ctx, saved)
		require.NoError(t, err)
		replaced, _, err := s.ReceiverIcon(ctx, receiver.ID)
		require.NoError(t, err)
		assert.Contains(t, string(replaced), `r="3"`)
		saved.IconData = []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><g></svg>`)
		_, err = s.SaveReceiver(ctx, saved)
		require.ErrorIs(t, err, signal.ErrInvalid)
		unchanged, _, err := s.ReceiverIcon(ctx, receiver.ID)
		require.NoError(t, err)
		assert.Equal(t, replaced, unchanged)
		saved.Icon = "slack"
		saved.IconData = nil
		_, err = s.SaveReceiver(ctx, saved)
		require.NoError(t, err)
		_, _, err = s.ReceiverIcon(ctx, receiver.ID)
		assert.ErrorIs(t, err, signal.ErrUnknown)
	})
	t.Run("enforces group membership and permits visible global receivers", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		a, b := createGroup(t, s, "A"), createGroup(t, s, "B")
		require.NoError(t, s.CreateLocalUser(t.Context(), "alice", "hash"))
		require.NoError(t, s.SetMembership(t.Context(), "admin", a, "alice", group.Viewer))
		record := signal.Receiver{
			Name:     "Custom",
			Kind:     signal.ReceiverWebhook,
			Icon:     icon.Custom,
			IconData: []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><circle r="2"/></svg>`),
		}
		private := createReceiver(t, s, scoped(t, "admin", b), record)
		visible := createReceiver(t, s, scoped(t, "admin", a), record)
		global := createReceiver(t, s, globalScope(t, "admin"), record)
		ctx := scoped(t, "alice", "")
		_, _, err := s.ReceiverIcon(ctx, private.ID)
		require.ErrorIs(t, err, signal.ErrUnknown)
		_, _, err = s.ReceiverIcon(ctx, visible.ID)
		require.NoError(t, err)
		_, _, err = s.ReceiverIcon(ctx, global.ID)
		require.NoError(t, err)
		require.NoError(t, s.DeleteReceiver(scoped(t, "admin", a), visible.ID))
		_, _, err = s.ReceiverIcon(ctx, visible.ID)
		require.ErrorIs(t, err, signal.ErrUnknown)
	})
}
