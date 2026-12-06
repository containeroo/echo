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
	go func() { defer close(done); run(leader, schedule, delivery) }()
	defer func() { cancel(); <-done }() // stop workers before releasing the session lock on close

	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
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
