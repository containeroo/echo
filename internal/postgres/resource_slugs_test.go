package postgres

import (
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResourceSlugs(t *testing.T) {
	t.Parallel()

	t.Run("scoped signals and globally unique automatic ping aliases", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		a := createGroup(t, s, "HQ")
		b := createGroup(t, s, "NAS")
		firstCtx := scoped(t, "admin", a)
		secondCtx := scoped(t, "admin", b)
		input := signal.SaveRequest{
			Title:         "SnapRAID / Backup!",
			AutoPingAlias: true,
			ExpectedEvery: time.Hour,
		}
		first := createSignal(t, s, firstCtx, input)
		second := createSignal(t, s, firstCtx, input)
		third := createSignal(t, s, secondCtx, input)
		assert.Equal(t, "snapraid-backup", first.Slug)
		assert.Equal(t, "snapraid-backup-2", second.Slug)
		assert.Equal(t, first.Slug, third.Slug)
		assert.Equal(t, "snapraid-backup", first.PingAlias)
		assert.Equal(t, "snapraid-backup-2", second.PingAlias)
		assert.Equal(t, "snapraid-backup-3", third.PingAlias)
		found, err := s.SignalByPath(firstCtx, first.Slug)
		require.NoError(t, err)
		assert.Equal(t, first.ID, found.ID)
		_, err = s.SignalByPath(firstCtx, first.ID)
		require.ErrorIs(t, err, signal.ErrUnknown)
		found, err = s.SignalByPath(secondCtx, third.Slug)
		require.NoError(t, err)
		assert.Equal(t, third.ID, found.ID)
		_, err = s.Signal(firstCtx, first.Slug)
		require.ErrorIs(t, err, signal.ErrUnknown)
		first.Title = "Renamed"
		_, err = s.SaveSignal(firstCtx, replacementRequest(first))
		require.NoError(t, err)
		require.NoError(t, s.MoveSignal(t.Context(), "admin", a, b, first.ID, nil))
		moved, err := s.Signal(secondCtx, first.ID)
		require.NoError(t, err)
		assert.Equal(t, "snapraid-backup-2", moved.Slug)
		assert.Equal(t, first.PingAlias, moved.PingAlias)
		assert.Equal(t, first.ID, moved.ID)
		require.NoError(t, s.Ping(t.Context(), moved.ID, ""))
		require.NoError(t, s.Ping(t.Context(), moved.PingAlias, ""))
		_, err = s.SignalByPath(firstCtx, first.ID)
		require.ErrorIs(t, err, signal.ErrUnknown)
		input.AutoPingAlias = false
		input.PingAlias = first.PingAlias
		_, err = s.SaveSignal(firstCtx, input)
		require.ErrorIs(t, err, signal.ErrInvalid)
		input.PingAlias = ""
		input.Title = "new"
		reserved := createSignal(t, s, firstCtx, input)
		assert.Equal(t, "new-2", reserved.Slug)
		assert.Empty(t, reserved.PingAlias)
	})

	t.Run("global and group receivers have independent namespaces", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		a := scoped(t, "admin", createGroup(t, s, "HQ"))
		b := scoped(t, "admin", createGroup(t, s, "NAS"))
		global := globalScope(t, "admin")
		input := signal.Receiver{Name: "Slack", Kind: signal.ReceiverWebhook}
		one := createReceiver(t, s, a, input)
		two := createReceiver(t, s, a, input)
		other := createReceiver(t, s, b, input)
		shared := createReceiver(t, s, global, input)
		assert.Equal(t, "slack", one.Slug)
		assert.Equal(t, "slack-2", two.Slug)
		assert.Equal(t, "slack", other.Slug)
		assert.Equal(t, "slack", shared.Slug)
		record, err := s.ReceiverByPath(a, "slack")
		require.NoError(t, err)
		assert.Equal(t, one.ID, record.ID)
		_, err = s.ReceiverByPath(a, one.ID)
		require.ErrorIs(t, err, signal.ErrUnknown)
		record.Name = "Renamed"
		_, err = s.SaveReceiver(a, record)
		require.NoError(t, err)
		record, err = s.ReceiverByPath(a, "slack")
		require.NoError(t, err)
		assert.Equal(t, "Renamed", record.Name)
		_, err = s.ReceiverByPath(a, shared.ID)
		assert.ErrorIs(t, err, signal.ErrUnknown)
		_, err = s.ReceiverByPath(b, one.ID)
		assert.ErrorIs(t, err, signal.ErrUnknown)
	})

}
