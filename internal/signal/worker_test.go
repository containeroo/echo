package signal

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// deliveryQueueFixture supplies committed delivery outcomes and an optional storage error.
type deliveryQueueFixture struct {
	Queue
	remaining []DeliveryResult
	failure   error
	deadline  time.Time
	calls     int
}

func (f *deliveryQueueFixture) DeliverNext(context.Context, func(context.Context, Receiver, Event) error) (DeliveryResult, error) {
	f.calls++
	if f.failure != nil {
		return DeliveryResult{}, f.failure
	}
	if len(f.remaining) == 0 {
		return DeliveryResult{}, nil
	}
	result := f.remaining[0]
	f.remaining = f.remaining[1:]
	return result, nil
}

func (f *deliveryQueueFixture) NextDeliveryDeadline(context.Context) (time.Time, error) {
	return f.deadline, nil
}

func TestDeliveryCycle(t *testing.T) {
	t.Parallel()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Run("continues after a committed delivery failure", func(t *testing.T) {
		t.Parallel()

		q := &deliveryQueueFixture{
			remaining: []DeliveryResult{
				{Attempted: true, Failure: errors.New("delivery failed")},
				{Attempted: true},
			},
			deadline: time.Now().Add(time.Hour),
		}

		deadline, err := deliveryCycle(t.Context(), q, nil, logger)
		require.NoError(t, err)
		assert.Equal(t, q.deadline, deadline)
		assert.Equal(t, 3, q.calls)
		assert.Empty(t, q.remaining)
	})

	t.Run("stops on a persistence error", func(t *testing.T) {
		t.Parallel()

		q := &deliveryQueueFixture{failure: errors.New("storage failed")}

		deadline, err := deliveryCycle(t.Context(), q, nil, logger)
		require.ErrorIs(t, err, q.failure)
		assert.True(t, deadline.IsZero())
		assert.Equal(t, 1, q.calls)
	})
}

func TestNextDeliveryWake(t *testing.T) {
	t.Parallel()
	now := time.Now()

	t.Run("no pending work", func(t *testing.T) {
		t.Parallel()
		assert.True(t, nextDeliveryWake(time.Time{}, now).IsZero())
	})

	t.Run("future deadline", func(t *testing.T) {
		t.Parallel()
		deadline := now.Add(time.Minute)
		assert.Equal(t, deadline, nextDeliveryWake(deadline, now))
	})

	t.Run("contended due work", func(t *testing.T) {
		t.Parallel()
		deadline := now.Add(-time.Second)
		assert.Equal(t, now.Add(deliveryContentionDelay), nextDeliveryWake(deadline, now))
	})
}

func TestRunScheduled(t *testing.T) {
	t.Parallel()

	t.Run("RunScheduled", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			wake := make(chan struct{}, 1)
			var cycles atomic.Int32

			go runScheduled(ctx, wake, slog.Default(), func() (time.Time, error) {
				if cycles.Add(1) == 2 {
					return time.Now().Add(time.Minute), nil
				}
				return time.Time{}, nil
			})
			synctest.Wait()
			time.Sleep(time.Hour)

			require.Equal(t, 1, int(cycles.Load()))

			wake <- struct{}{}
			synctest.Wait()

			require.Equal(t, 2, int(cycles.Load()))

			time.Sleep(time.Minute)
			synctest.Wait()

			require.Equal(t, 3, int(cycles.Load()))

			cancel()
			synctest.Wait()
		})

	})
}

// idleWorkerQueue records idle probes without sharing mutable state between delivery workers.
type idleWorkerQueue struct {
	Queue
	calls atomic.Int32
}

func (q *idleWorkerQueue) DeliverNext(context.Context, func(context.Context, Receiver, Event) error) (DeliveryResult, error) {
	q.calls.Add(1)
	return DeliveryResult{}, nil
}

func (q *idleWorkerQueue) NextDeliveryDeadline(context.Context) (time.Time, error) {
	return time.Time{}, nil
}

func TestDeliveryWorkers(t *testing.T) {
	t.Parallel()

	t.Run("one committed wake reaches all idle workers and cancellation joins them", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			q := &idleWorkerQueue{}
			wake := make(chan struct{}, 1)
			done := make(chan struct{})
			go func() {
				defer close(done)
				runDeliveryWorkers(ctx, q, nil, slog.Default(), wake, 4)
			}()
			synctest.Wait()
			require.Equal(t, int32(4), q.calls.Load())

			wake <- struct{}{}
			synctest.Wait()
			require.Equal(t, int32(8), q.calls.Load())

			time.Sleep(time.Hour)
			synctest.Wait()
			require.Equal(t, int32(8), q.calls.Load())

			cancel()
			<-done
		})
	})
}

func TestWorkerDiagnostics(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&output, nil))
	q := &deliveryQueueFixture{
		remaining: []DeliveryResult{{
			Attempted:  true,
			Failure:    errors.New("private-token"),
			Diagnostic: "Receiver delivery failed",
			DeliveryID: "event-receiver",
			ReceiverID: "receiver",
			SignalID:   "signal",
			Attempt:    2,
			Status:     DeliveryRetrying,
		}},
	}
	_, err := deliveryCycle(t.Context(), q, nil, logger)
	require.NoError(t, err)
	assert.Contains(t, output.String(), "event-receiver")
	assert.Contains(t, output.String(), "attempt=2")
	assert.NotContains(t, output.String(), "private-token")
}

func TestWorkerRetriesStorageFailure(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var cycles atomic.Int32
		done := make(chan struct{})
		go func() {
			defer close(done)
			runScheduled(ctx, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), func() (time.Time, error) {
				if cycles.Add(1) == 1 {
					return time.Time{}, errors.New("database unavailable")
				}
				return time.Time{}, nil
			})
		}()
		synctest.Wait()
		require.Equal(t, int32(1), cycles.Load())
		time.Sleep(workerErrorRetryDelay)
		synctest.Wait()
		require.Equal(t, int32(2), cycles.Load())
		cancel()
		<-done
	})
}
