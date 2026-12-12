package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWorkerLeadership(t *testing.T) {
	t.Parallel()

	t.Run("elects one leader, wakes on committed work and elects a successor", func(t *testing.T) {
		t.Parallel()

		testWorkerLeadership(t, testStore(t))
	})
	t.Run("returning worker releases leadership without another notification", func(t *testing.T) {
		t.Parallel()

		s := testStore(t)
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()

		called := false
		run := func(context.Context, <-chan struct{}, <-chan struct{}) {
			called = true
		}
		require.NoError(t, s.WithWorkerLeadership(ctx, run))
		require.True(t, called)

		called = false
		// The backend may still be closing its session after the client returns.
		for !called && ctx.Err() == nil {
			require.NoError(t, s.WithWorkerLeadership(ctx, run))
			if !called {
				time.Sleep(10 * time.Millisecond)
			}
		}
		require.True(t, called, "the previous session must release its advisory lock")
	})
}

func TestIndependentDeliverySubscriptions(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ready := make(chan (<-chan struct{}), 2)
	done := make(chan error, 2)
	for range 2 {
		go func() {
			done <- s.WithDeliveryNotifications(ctx, func(worker context.Context, wake <-chan struct{}) {
				ready <- wake
				<-worker.Done()
			})
		}()
	}
	var wakes [2]<-chan struct{}
	for i := range wakes {
		select {
		case wakes[i] = <-ready:
		case <-ctx.Done():
			t.Fatal("dispatcher did not subscribe")
		}
	}
	_, err := s.db.Exec(ctx, `SELECT pg_notify('echo_delivery', '')`)
	require.NoError(t, err)
	for _, wake := range wakes {
		select {
		case <-wake:
		case <-ctx.Done():
			t.Fatal("dispatcher did not receive wake-up")
		}
	}
	cancel()
	for range 2 {
		require.ErrorIs(t, <-done, context.Canceled)
	}
}

// testWorkerLeadership exercises notification wakeups during a leadership session.
func testWorkerLeadership(t *testing.T, s *Store) {
	id := createGroup(t, s, "Leadership")
	ctx, cancel := context.WithTimeout(
		group.WithScope(t.Context(), group.Scope{
			Actor:   "admin",
			GroupID: id,
		}),
		10*time.Second,
	)
	defer cancel()

	type signals struct {
		schedule <-chan struct{}
		delivery <-chan struct{}
	}
	elected := make(chan signals, 1)
	exited := make(chan error, 1)
	start := func() {
		go func() {
			exited <- s.WithWorkerLeadership(ctx, func(leader context.Context, schedule, delivery <-chan struct{}) {
				elected <- signals{schedule, delivery}
				<-leader.Done()
			})
		}()
	}

	awaitElection := func() signals {
		t.Helper()

		select {
		case sig := <-elected:
			return sig
		case err := <-exited:
			require.FailNow(t, "election ended early", "%v", err)
		case <-ctx.Done():
			require.NoError(t, ctx.Err())
		}

		return signals{}
	}
	start()
	sig := awaitElection()
	withWorkerLeadershipErr := s.WithWorkerLeadership(ctx, func(context.Context, <-chan struct{}, <-chan struct{}) {
		assert.Fail(t, "second session acquired leadership")
	})
	require.NoError(t, withWorkerLeadershipErr)

	m := createSignal(
		t,
		s,
		ctx,
		signal.Record{Title: "Election", ExpectedEvery: time.Hour},
	)
	// Creating a waiting signal is silent; its first ping introduces a deadline.
	require.NoError(t, s.Ping(ctx, m.ID, ""))
	select {
	case <-sig.schedule:
	case <-ctx.Done():
		require.FailNow(t, "no wake-up for newly armed signal")
	}
	// A separate pooled connection enqueues a recovery and wakes the leader.
	r := createReceiver(t, s, ctx, signal.Receiver{Name: "Election ops", Kind: "webhook"})
	_, err := s.db.Exec(
		ctx,
		`
INSERT INTO signal_receivers (signal_id, receiver_id)
VALUES ($1, $2)
`,
		m.ID,
		r.ID,
	)
	require.NoError(t, err)
	require.NoError(t, s.Ping(ctx, m.ID, ""))

	_, err = s.db.Exec(
		ctx,
		`
UPDATE signals
SET last_ping = now() - interval '2 hours'
WHERE id = $1
`,
		m.ID,
	)
	require.NoError(t, err)
	requireMarkMissing(t, s, ctx)
	select {
	case <-sig.delivery:
	case <-ctx.Done():
		require.FailNow(t, "no wake-up for committed delivery")
	}
	require.NoError(t, s.Ping(ctx, m.ID, ""))

	_, err = s.db.Exec(ctx, `
SELECT pg_terminate_backend(pid)
FROM pg_locks
WHERE locktype = 'advisory'
  AND classid = 1846375901
  AND objid = 'signals'::regclass::oid
  AND database = (SELECT oid
    FROM pg_database
    WHERE datname = current_database()
)
`)
	require.NoError(t, err)
	select {
	case err := <-exited:
		require.Error(t, err)
	case <-ctx.Done():
		require.FailNow(t, "leader did not stop")
	}
	start()
	awaitElection()
	deadline, err := s.NextSignalDeadline(ctx)
	require.NoError(t, err)
	require.WithinDuration(t, time.Now().Add(time.Hour), deadline, 5*time.Second)

	_, err = s.db.Exec(
		ctx,
		`
DELETE FROM signals
WHERE id = $1
`,
		m.ID,
	)
	require.NoError(t, err)

	cancel()
	select {
	case err := <-exited:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Second * 3):
		require.FailNow(t, "leader did not shut down")
	}
}
