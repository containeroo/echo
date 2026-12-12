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

// WithWorkerLeadership runs workers under a dedicated PostgreSQL session advisory lock.
func (s *Store) WithWorkerLeadership(ctx context.Context, run func(context.Context, <-chan struct{}, <-chan struct{})) error {
	// Keep the advisory lock and LISTEN subscriptions on the same dedicated session.
	conn, err := pgx.ConnectConfig(ctx, s.db.Config().ConnConfig)
	if err != nil {
		return err
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), connectionCloseTimeout)
		defer cancel()

		_ = conn.Close(closeCtx)
	}()

	var acquired bool
	err = conn.QueryRow(ctx, `
SELECT pg_try_advisory_lock($1::int, 'signals'::regclass::oid::int)
`, workerLockNamespace).Scan(&acquired)
	if err != nil || !acquired {
		return err
	}

	// Subscribe before workers read deadlines so a concurrent commit cannot be lost between reading and waiting.
	if _, err = conn.Exec(ctx, `
LISTEN echo_schedule;
LISTEN echo_delivery
`); err != nil {
		return err
	}

	leader, cancel := context.WithCancel(ctx)
	schedule, delivery := make(chan struct{}, 1), make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		// A returned worker callback must also wake the listener and release leadership.
		defer cancel()
		run(leader, schedule, delivery)
	}()
	defer func() {
		// Stop workers before releasing the dedicated session lock on close.
		cancel()
		<-done
	}()

	return listenWorkerNotifications(ctx, leader, conn, schedule, delivery)
}

// listenWorkerNotifications forwards committed changes until the leader session ends.
func listenWorkerNotifications(ctx, leader context.Context, conn *pgx.Conn, schedule, delivery chan<- struct{}) error {
	for {
		n, err := conn.WaitForNotification(leader)
		if err != nil {
			// Parent cancellation is a shutdown; callback completion is a normal session exit.
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if leader.Err() != nil {
				return nil
			}
			return err
		}

		wake := schedule
		if n.Channel == "echo_delivery" {
			wake = delivery
		}
		select {
		case wake <- struct{}{}:
		default: // a queued wakeup already covers this change; workers reread durable state
		}
	}
}

// WithDeliveryNotifications subscribes one dispatcher to committed queue changes without taking leadership.
func (s *Store) WithDeliveryNotifications(ctx context.Context, run func(context.Context, <-chan struct{})) error {
	conn, err := pgx.ConnectConfig(ctx, s.db.Config().ConnConfig)
	if err != nil {
		return err
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), connectionCloseTimeout)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()
	if _, err := conn.Exec(ctx, `LISTEN echo_delivery`); err != nil {
		return err
	}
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
		default:
		}
	}
}
