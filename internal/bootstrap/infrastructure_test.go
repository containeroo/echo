package bootstrap

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestWorkersClose(t *testing.T) {
	t.Parallel()

	t.Run("nil worker is a no-op", func(t *testing.T) {
		t.Parallel()

		var worker *Workers
		assert.NotPanics(t, worker.Close)
	})

	t.Run("cancels and joins the worker", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan struct{})

		go func() {
			defer close(done)
			<-ctx.Done()
		}()

		worker := &Workers{
			cancel: cancel,
			done:   done,
		}
		worker.Close()

		assert.ErrorIs(t, ctx.Err(), context.Canceled)
		select {
		case <-done:
		default:
			t.Fatal("Close returned before worker exited")
		}
	})
}
