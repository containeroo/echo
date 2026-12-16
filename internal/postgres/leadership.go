package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// workerLockNamespace identifies the session advisory lock namespace shared by workers and maintenance.
	workerLockNamespace int32 = 1846375901
	// connectionCloseTimeout bounds closing dedicated database connections.
	connectionCloseTimeout = 3 * time.Second
)

// closeWorkerConnection releases a dedicated PostgreSQL session even after shutdown cancellation.
func closeWorkerConnection(conn *pgx.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), connectionCloseTimeout)
	defer cancel()

	_ = conn.Close(ctx)
}

// WithSchedulerLeadership runs the scheduler under a dedicated PostgreSQL session advisory lock.
func (s *Store) WithSchedulerLeadership(ctx context.Context, run func(context.Context, <-chan struct{})) error {
	// Keep the advisory lock and schedule subscription on the same dedicated session.
	conn, err := pgx.ConnectConfig(ctx, s.db.Config().ConnConfig)
	if err != nil {
		return err
	}
	defer closeWorkerConnection(conn)

	var acquired bool
	err = conn.QueryRow(ctx, `
SELECT pg_try_advisory_lock($1::int, 'signals'::regclass::oid::int)
`, workerLockNamespace).Scan(&acquired)
	if err != nil || !acquired {
		return err
	}

	if _, err := conn.Exec(ctx, `LISTEN echo_schedule`); err != nil {
		return err
	}

	return runNotificationSession(ctx, conn, run)
}

// WithDeliveryNotifications subscribes one dispatcher to committed queue changes without taking leadership.
func (s *Store) WithDeliveryNotifications(ctx context.Context, run func(context.Context, <-chan struct{})) error {
	conn, err := pgx.ConnectConfig(ctx, s.db.Config().ConnConfig)
	if err != nil {
		return err
	}
	defer closeWorkerConnection(conn)

	if _, err := conn.Exec(ctx, `LISTEN echo_delivery`); err != nil {
		return err
	}

	return runNotificationSession(ctx, conn, run)
}

// runNotificationSession joins the worker before the caller releases its dedicated connection.
func runNotificationSession(ctx context.Context, conn *pgx.Conn, run func(context.Context, <-chan struct{})) error {
	// LISTEN is already committed: work arriving during the initial durable read cannot lose its wakeup.
	worker, cancel := context.WithCancel(ctx)
	wake := make(chan struct{}, 1)
	done := make(chan struct{})

	go func() {
		defer close(done)
		defer cancel()
		run(worker, wake)
	}()

	defer func() {
		cancel()
		<-done
	}()

	return listenNotifications(ctx, worker, conn, wake)
}

// listenNotifications coalesces wakeups until cancellation, callback completion or session loss.
func listenNotifications(ctx, worker context.Context, conn *pgx.Conn, wake chan<- struct{}) error {
	for {
		if _, err := conn.WaitForNotification(worker); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if worker.Err() != nil {
				return nil
			}
			return err
		}

		select {
		case wake <- struct{}{}:
		default: // the worker will reread durable state after consuming the pending wakeup
		}
	}
}
