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
	DeliveryStore
	// remaining lists pending delivery results in processing order.
	remaining []DeliveryResult
	failure   error
	deadline  time.Time
	calls     int
}

func (f *deliveryQueueFixture) ClaimDelivery(context.Context) (*DeliveryClaim, error) {
	f.calls++
	if f.failure != nil {
		return nil, f.failure
	}
	if len(f.remaining) == 0 {
		return nil, nil
	}
	return &DeliveryClaim{SendDeadline: time.Now().Add(DeliveryAttemptTimeout)}, nil
}

func (f *deliveryQueueFixture) CompleteDelivery(context.Context, *DeliveryClaim, error) (DeliveryResult, error) {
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

		deadline, err := deliveryCycle(t.Context(), q, func(context.Context, Receiver, Event) error { return nil }, logger)
		require.NoError(t, err)
		assert.Equal(t, q.deadline, deadline)
		assert.Equal(t, 3, q.calls)
		assert.Empty(t, q.remaining)
	})

	t.Run("stops on a persistence error", func(t *testing.T) {
		t.Parallel()

		q := &deliveryQueueFixture{failure: errors.New("storage failed")}

		deadline, err := deliveryCycle(t.Context(), q, func(context.Context, Receiver, Event) error { return nil }, logger)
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
			var wakes []SchedulerWake

			go runScheduledWithFallback(ctx, wake, slog.Default(), func() (time.Time, error) {
				if cycles.Add(1) == 2 {
					return time.Now().Add(time.Minute), nil
				}
				return time.Time{}, nil
			}, func(reason SchedulerWake) { wakes = append(wakes, reason) },
				0)
			synctest.Wait()
			time.Sleep(time.Hour)

			require.Equal(t, 1, int(cycles.Load()))

			wake <- struct{}{}
			synctest.Wait()

			require.Equal(t, 2, int(cycles.Load()))

			time.Sleep(time.Minute)
			synctest.Wait()

			require.Equal(t, 3, int(cycles.Load()))
			assert.Equal(t, []SchedulerWake{WakeNotification, WakeDeadline}, wakes)

			cancel()
			synctest.Wait()
		})
	})
}

func TestSchedulerFallbackWake(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var cycles atomic.Int32
		var wakes []SchedulerWake
		go runScheduledWithFallback(ctx, nil, slog.Default(), func() (time.Time, error) {
			cycles.Add(1)
			return time.Time{}, nil
		}, func(reason SchedulerWake) { wakes = append(wakes, reason) }, 30*time.Second)
		synctest.Wait()
		require.Equal(t, int32(1), cycles.Load())
		time.Sleep(30 * time.Second)
		synctest.Wait()
		require.Equal(t, int32(2), cycles.Load())
		assert.Equal(t, []SchedulerWake{WakeFallback}, wakes)
		cancel()
		synctest.Wait()
	})
}

// idleWorkerQueue records idle probes without sharing mutable state between delivery workers.
type idleWorkerQueue struct {
	DeliveryStore
	// calls counts claim attempts from concurrent delivery workers.
	calls atomic.Int32
	// unavailable injects a recoverable storage failure without racing with workers.
	unavailable atomic.Bool
}

func (q *idleWorkerQueue) ClaimDelivery(context.Context) (*DeliveryClaim, error) {
	q.calls.Add(1)
	if q.unavailable.Load() {
		return nil, errors.New("queue unavailable")
	}
	return nil, nil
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
				runDeliveryWorkers(ctx, q, nil, slog.Default(), wake, 4, nil)
			}()
			synctest.Wait()
			require.Equal(t, int32(4), q.calls.Load())

			wake <- struct{}{}
			synctest.Wait()
			require.Equal(t, int32(8), q.calls.Load())

			time.Sleep(time.Hour)
			synctest.Wait()
			require.Equal(t, int32(8+4*int(time.Hour/deliveryFallbackInterval)), q.calls.Load())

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
	_, err := deliveryCycle(t.Context(), q, func(context.Context, Receiver, Event) error { return nil }, logger)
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
		var wakes []SchedulerWake
		done := make(chan struct{})
		go func() {
			defer close(done)
			runScheduledWithFallback(ctx, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), func() (time.Time, error) {
				if cycles.Add(1) == 1 {
					return time.Time{}, errors.New("database unavailable")
				}
				return time.Time{}, nil
			}, func(reason SchedulerWake) { wakes = append(wakes, reason) },
				0)
		}()
		synctest.Wait()
		require.Equal(t, int32(1), cycles.Load())
		time.Sleep(workerErrorRetryDelay)
		synctest.Wait()
		require.Equal(t, int32(2), cycles.Load())
		assert.Equal(t, []SchedulerWake{WakeRetry}, wakes)
		cancel()
		<-done
	})
}

// scheduleQueueFixture records scheduler operation order and independent failures.
type scheduleQueueFixture struct {
	SchedulerStore
	calls       []string
	markErr     error
	deadlineErr error
	deadline    time.Time
}

func (f *scheduleQueueFixture) MarkMissing(context.Context) (int, error) {
	f.calls = append(f.calls, "mark")
	return 0, f.markErr
}

func (f *scheduleQueueFixture) NextSignalDeadline(context.Context) (time.Time, error) {
	f.calls = append(f.calls, "deadline")
	return f.deadline, f.deadlineErr
}

func TestScheduleCycle(t *testing.T) {
	t.Parallel()
	t.Run("commits overdue transitions before computing deadline", func(t *testing.T) {
		t.Parallel()
		f := &scheduleQueueFixture{deadline: time.Now().Add(time.Hour)}
		deadline, err := scheduleCycle(t.Context(), f)
		require.NoError(t, err)
		assert.Equal(t, f.deadline, deadline)
		assert.Equal(t, []string{"mark", "deadline"}, f.calls)
	})
	t.Run("failed transition does not compute deadline", func(t *testing.T) {
		t.Parallel()
		failure := errors.New("private storage detail")
		f := &scheduleQueueFixture{markErr: failure}
		deadline, err := scheduleCycle(t.Context(), f)
		require.ErrorIs(t, err, failure)
		assert.True(t, deadline.IsZero())
		assert.Equal(t, []string{"mark"}, f.calls)
		assert.Equal(t, "mark missing", err.Error())
		assert.Equal(t, "mark missing", workerOperation(err))
	})
	t.Run("deadline failure retains safe operation", func(t *testing.T) {
		t.Parallel()
		failure := errors.New("private storage detail")
		f := &scheduleQueueFixture{deadlineErr: failure}
		_, err := scheduleCycle(t.Context(), f)
		require.ErrorIs(t, err, failure)
		assert.Equal(t, "next signal deadline", err.Error())
		assert.Equal(t, []string{"mark", "deadline"}, f.calls)
	})
}

// leaderQueueFixture supplies independent idle worker operations and counts invocations.
type leaderQueueFixture struct {
	SchedulerStore
	elections   atomic.Int32
	schedules   atomic.Int32
	electionErr error
	standby     bool
	markFailure atomic.Bool
}

func (f *leaderQueueFixture) WithSchedulerLeadership(ctx context.Context, run func(context.Context, <-chan struct{})) error {
	f.elections.Add(1)
	if f.electionErr != nil {
		return f.electionErr
	}
	if f.standby {
		return nil
	}
	run(ctx, make(chan struct{}))
	return ctx.Err()
}

func (f *leaderQueueFixture) MarkMissing(context.Context) (int, error) {
	f.schedules.Add(1)
	if f.markFailure.Load() {
		return 0, errors.New("storage unavailable")
	}
	return 0, nil
}

func (f *leaderQueueFixture) NextSignalDeadline(context.Context) (time.Time, error) {
	return time.Time{}, nil
}

func TestRunSchedulerWorker(t *testing.T) {
	t.Parallel()
	t.Run("cancellation joins the elected scheduler", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			q := &leaderQueueFixture{}
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			done := make(chan struct{})
			var ready atomic.Bool
			go func() { defer close(done); RunSchedulerWorker(ctx, q, logger, nil, ready.Store) }()
			synctest.Wait()
			assert.True(t, ready.Load())
			assert.Equal(t, int32(1), q.elections.Load())
			assert.Equal(t, int32(1), q.schedules.Load())
			cancel()
			synctest.Wait()
			select {
			case <-done:
			default:
				t.Fatal("workers did not return after cancellation")
			}
			assert.False(t, ready.Load())
		})
	})
	t.Run("healthy standby is ready without leadership", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			q := &leaderQueueFixture{standby: true}
			var ready atomic.Bool
			done := make(chan struct{})
			go func() { defer close(done); RunSchedulerWorker(ctx, q, slog.Default(), nil, ready.Store) }()
			synctest.Wait()
			assert.True(t, ready.Load())
			assert.Zero(t, q.schedules.Load())
			cancel()
			<-done
			assert.False(t, ready.Load())
		})
	})
	t.Run("failed scheduler cycle recovers and becomes ready", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			q := &leaderQueueFixture{}
			q.markFailure.Store(true)
			var ready atomic.Bool
			done := make(chan struct{})
			go func() { defer close(done); RunSchedulerWorker(ctx, q, slog.Default(), nil, ready.Store) }()
			synctest.Wait()
			assert.False(t, ready.Load())
			q.markFailure.Store(false)
			time.Sleep(workerErrorRetryDelay)
			synctest.Wait()
			assert.True(t, ready.Load())

			q.markFailure.Store(true)
			time.Sleep(schedulerFallbackInterval)
			synctest.Wait()
			assert.False(t, ready.Load())
			cancel()
			<-done
		})
	})
	t.Run("failed election backs off before retry and cancels promptly", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			q := &leaderQueueFixture{electionErr: errors.New("storage unavailable")}
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			done := make(chan struct{})
			go func() { defer close(done); RunSchedulerWorker(ctx, q, logger, nil, nil) }()
			synctest.Wait()
			require.Equal(t, int32(1), q.elections.Load())
			time.Sleep(leaderRetryDelay - time.Nanosecond)
			synctest.Wait()
			require.Equal(t, int32(1), q.elections.Load())
			time.Sleep(leaderRetryJitter + time.Nanosecond)
			synctest.Wait()
			require.Equal(t, int32(2), q.elections.Load())
			cancel()
			synctest.Wait()
			select {
			case <-done:
			default:
				t.Fatal("election retry did not stop")
			}
		})
	})
}

// dispatcherFixture provides independent subscription sessions for lifecycle tests.
type dispatcherFixture struct {
	calls   atomic.Int32 // Subscription attempts.
	failure error        // Optional connection error before invoking the callback.
}

func (f *dispatcherFixture) WithDeliveryNotifications(ctx context.Context, run func(context.Context, <-chan struct{})) error {
	f.calls.Add(1)
	if f.failure != nil {
		return f.failure
	}
	run(ctx, nil)
	return ctx.Err()
}

func TestDispatcherSessionReadiness(t *testing.T) {
	t.Parallel()
	t.Run("readiness follows the usable subscription lifetime", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var ready atomic.Bool
			q := &idleWorkerQueue{}
			subscriber := &dispatcherFixture{}
			done := make(chan struct{})
			go func() {
				defer close(done)
				RunDispatcher(ctx, subscriber, q, nil, slog.Default(), 2, ready.Store)
			}()
			synctest.Wait()
			assert.True(t, ready.Load())
			assert.Equal(t, int32(2), q.calls.Load())
			cancel()
			<-done
			assert.False(t, ready.Load())
		})
	})
	t.Run("live subscription with failed queue operations is not ready", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var ready atomic.Bool
			q := &idleWorkerQueue{}
			q.unavailable.Store(true)
			subscriber := &dispatcherFixture{}
			done := make(chan struct{})
			go func() {
				defer close(done)
				RunDispatcher(ctx, subscriber, q, nil, slog.Default(), 1, ready.Store)
			}()
			synctest.Wait()
			assert.Equal(t, int32(1), subscriber.calls.Load())
			assert.Equal(t, int32(1), q.calls.Load())
			assert.False(t, ready.Load())

			q.unavailable.Store(false)
			time.Sleep(workerErrorRetryDelay)
			synctest.Wait()
			assert.Equal(t, int32(1), subscriber.calls.Load())
			assert.Equal(t, int32(2), q.calls.Load())
			assert.True(t, ready.Load())
			cancel()
			<-done
			assert.False(t, ready.Load())
		})
	})

	t.Run("failed connection never reports ready", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var ready atomic.Bool
			subscriber := &dispatcherFixture{failure: errors.New("connection failed")}
			done := make(chan struct{})
			go func() {
				defer close(done)
				RunDispatcher(ctx, subscriber, &idleWorkerQueue{}, nil, slog.Default(), 1, ready.Store)
			}()
			synctest.Wait()
			assert.False(t, ready.Load())
			assert.Equal(t, int32(1), subscriber.calls.Load())
			cancel()
			<-done
		})
	})
}

// reconnectingDispatcherFixture loses its first subscription and keeps the next one active.
type reconnectingDispatcherFixture struct {
	calls atomic.Int32 // Subscription attempts.
}

func (f *reconnectingDispatcherFixture) WithDeliveryNotifications(ctx context.Context, run func(context.Context, <-chan struct{})) error {
	if f.calls.Add(1) == 1 {
		session, cancel := context.WithCancel(ctx)
		cancel()
		run(session, nil)
		return errors.New("subscription lost")
	}
	run(ctx, nil)
	return ctx.Err()
}

func TestDispatcherReconnectReadiness(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var ready atomic.Bool
		subscriber := &reconnectingDispatcherFixture{}
		done := make(chan struct{})
		go func() {
			defer close(done)
			RunDispatcher(ctx, subscriber, &idleWorkerQueue{}, nil, slog.Default(), 1, ready.Store)
		}()
		synctest.Wait()
		assert.False(t, ready.Load())
		assert.Equal(t, int32(1), subscriber.calls.Load())
		time.Sleep(leaderRetryDelay + leaderRetryJitter)
		synctest.Wait()
		assert.True(t, ready.Load())
		assert.Equal(t, int32(2), subscriber.calls.Load())
		cancel()
		<-done
		assert.False(t, ready.Load())
	})
}

func TestRunScheduledDrainsOverdueBatches(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		var cycles atomic.Int32
		var wakes []SchedulerWake

		go runScheduledWithFallback(ctx, nil, slog.Default(), func() (time.Time, error) {
			if cycles.Add(1) < 3 {
				return time.Now().Add(-time.Second), nil
			}
			return time.Time{}, nil
		}, func(reason SchedulerWake) { wakes = append(wakes, reason) }, 0)

		synctest.Wait()
		require.Equal(t, int32(3), cycles.Load())
		assert.Equal(t, []SchedulerWake{WakeDeadline, WakeDeadline}, wakes)
		cancel()
		synctest.Wait()
	})
}
