package metrics

import (
	"context"
	"errors"
	"testing"

	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInstrumentSender(t *testing.T) {
	t.Parallel()

	t.Run("records success and failures without receiver identity", func(t *testing.T) {
		t.Parallel()

		r := NewRegistry(true, "test", nil)
		failure := errors.New("private-error")
		send := r.InstrumentSender(func(_ context.Context, receiver signal.Receiver, _ signal.Event) error {
			if receiver.Kind == "email" {
				return failure
			}
			return nil
		})
		sendErr := send(t.Context(), signal.Receiver{Kind: "webhook", ID: "private-id"}, signal.Event{})
		require.NoError(t, sendErr)

		sendErr2 := send(t.Context(), signal.Receiver{Kind: "email"}, signal.Event{})
		require.ErrorIs(t, sendErr2, failure)

		output := scrape(t, r)
		assert.Contains(
			t,
			output,
			`echo_notification_attempts_total{kind="webhook",outcome="success",source="queued"} 1`,
		)
		assert.Contains(
			t,
			output,
			`echo_notification_attempts_total{kind="email",outcome="error",source="queued"} 1`,
		)
		assert.Contains(t, output, `echo_notification_duration_seconds_count{kind="email",source="queued"} 1`)
		assert.NotContains(t, output, "private-")
	})
}

func TestInstrumentTestSender(t *testing.T) {
	t.Parallel()

	t.Run("manual tests are separate from queued deliveries", func(t *testing.T) {
		t.Parallel()

		r := NewRegistry(true, "test", nil)
		send := r.InstrumentTestSender(func(context.Context, signal.Receiver, signal.EventKind) error {
			return nil
		})
		sendErr := send(t.Context(), signal.Receiver{Kind: "webhook"}, "missing")
		require.NoError(t, sendErr)

		output := scrape(t, r)
		assert.Contains(
			t,
			output,
			`echo_notification_attempts_total{kind="webhook",outcome="success",source="test"} 1`,
		)
		assert.NotContains(t, output, `source="queued"`)
	})
}
