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

	"github.com/containeroo/echo/internal/maintenance"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// deliveryQueueFixture supplies committed delivery outcomes and an optional storage error.
type deliveryQueueFixture struct {
	// Queue supplies the operations outside this fixture.
	Queue
	// remaining lists pending delivery results in processing order.
	remaining []DeliveryResult
	// failure simulates a queue processing error.
	failure error
	// deadline sets the next deadline returned to the worker.
	deadline time.Time
	// calls tracks calls made by the code under test.
	calls int
}

// DeliverNext simulates one delivery cycle for the worker under test.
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

// NextDeliveryDeadline supplies the next wakeup for the delivery loop.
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
	// Queue supplies the operations outside this fixture.
	Queue
	// calls tracks calls made by the code under test.
	calls atomic.Int32
}

// DeliverNext simulates one delivery cycle for the worker under test.
func (q *idleWorkerQueue) DeliverNext(context.Context, func(context.Context, Receiver, Event) error) (DeliveryResult, error) {
	q.calls.Add(1)
	return DeliveryResult{}, nil
}

// NextDeliveryDeadline supplies the next wakeup for the delivery loop.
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

// scheduleQueueFixture records scheduler operation order and independent failures.
type scheduleQueueFixture struct {
	// Queue supplies the operations outside this fixture.
	Queue
	// calls tracks calls made by the code under test.
	calls []string
	// markErr simulates an error marking signals missing.
	markErr error
	// deadlineErr simulates a failed deadline lookup.
	deadlineErr error
	// deadline sets the next deadline returned to the worker.
	deadline time.Time
}

// MarkMissing simulates the scheduling worker's overdue-signal pass.
func (f *scheduleQueueFixture) MarkMissing(context.Context) error {
	f.calls = append(f.calls, "mark")
	return f.markErr
}

// NextSignalDeadline supplies the next wakeup for the scheduling loop.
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
	// Queue supplies the operations outside this fixture.
	Queue
	// elections counts leadership attempts.
	elections atomic.Int32
	// schedules counts scheduling cycles.
	schedules atomic.Int32
	// deliveries counts delivery attempts during the leadership session.
	deliveries atomic.Int32
	// maintenanceReads counts maintenance status checks.
	maintenanceReads atomic.Int32
	// electionErr simulates a failed leadership session.
	electionErr error
}

// WithWorkerLeadership simulates leadership acquisition for the worker session.
func (f *leaderQueueFixture) WithWorkerLeadership(ctx context.Context, run func(context.Context, <-chan struct{}, <-chan struct{})) error {
	f.elections.Add(1)
	if f.electionErr != nil {
		return f.electionErr
	}
	run(ctx, make(chan struct{}), make(chan struct{}))
	return ctx.Err()
}

// MarkMissing simulates the scheduling worker's overdue-signal pass.
func (f *leaderQueueFixture) MarkMissing(context.Context) error { f.schedules.Add(1); return nil }

// NextSignalDeadline supplies the next wakeup for the scheduling loop.
func (f *leaderQueueFixture) NextSignalDeadline(context.Context) (time.Time, error) {
	return time.Time{}, nil
}

// DeliverNext simulates one delivery cycle for the worker under test.
func (f *leaderQueueFixture) DeliverNext(context.Context, func(context.Context, Receiver, Event) error) (DeliveryResult, error) {
	f.deliveries.Add(1)
	return DeliveryResult{}, nil
}

// NextDeliveryDeadline supplies the next wakeup for the delivery loop.
func (f *leaderQueueFixture) NextDeliveryDeadline(context.Context) (time.Time, error) {
	return time.Time{}, nil
}

// MaintenanceStatus supplies the worker's view of the maintenance schedule.
func (f *leaderQueueFixture) MaintenanceStatus(context.Context) (maintenance.Status, error) {
	f.maintenanceReads.Add(1)
	return maintenance.Status{Next: time.Now().Add(time.Hour)}, nil
}
func TestRunWorkers(t *testing.T) {
	t.Parallel()
	t.Run("cancellation joins all elected worker loops", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			q := &leaderQueueFixture{}
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			done := make(chan struct{})
			go func() { defer close(done); RunWorkers(ctx, q, nil, logger, 2) }()
			synctest.Wait()
			assert.Equal(t, int32(1), q.elections.Load())
			assert.Equal(t, int32(1), q.schedules.Load())
			assert.Equal(t, int32(2), q.deliveries.Load())
			assert.Equal(t, int32(1), q.maintenanceReads.Load())
			cancel()
			synctest.Wait()
			select {
			case <-done:
			default:
				t.Fatal("workers did not return after cancellation")
			}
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
			go func() { defer close(done); RunWorkers(ctx, q, nil, logger, 2) }()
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
