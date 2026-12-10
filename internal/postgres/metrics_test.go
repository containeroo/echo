package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCounts(t *testing.T) {
	t.Parallel()

	t.Run("tracks persisted alert and pending delivery transitions", func(t *testing.T) {
		t.Parallel()

		store := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, store, "Operations"))
		signals, alerting, pending, err := store.Counts(ctx)
		require.NoError(t, err)
		assert.Zero(t, signals)
		assert.Zero(t, alerting)
		assert.Zero(t, pending)
		receiver := createReceiver(t, store, ctx, signal.Receiver{Name: "Ops", Kind: signal.ReceiverWebhook})
		record := createSignal(t, store, ctx, signal.Record{
			Title: "Backup",
			Schedule: signal.Schedule{
				ExpectedEvery: time.Hour,
			},
			Receivers: []string{receiver.ID},
		})
		require.NoError(t, store.Fail(ctx, record.ID, ""))
		signals, alerting, pending, err = store.Counts(ctx)
		require.NoError(t, err)
		assert.Equal(t, int64(1), signals)
		assert.Equal(t, int64(1), alerting)
		assert.Equal(t, int64(1), pending)
		result, err := store.DeliverNext(ctx, func(context.Context, signal.Receiver, signal.Event) error { return nil })
		require.NoError(t, err)
		require.True(t, result.Attempted)
		require.NoError(t, result.Failure)
		signals, alerting, pending, err = store.Counts(ctx)
		require.NoError(t, err)
		assert.Equal(t, int64(1), signals)
		assert.Equal(t, int64(1), alerting)
		assert.Zero(t, pending)
	})
}
