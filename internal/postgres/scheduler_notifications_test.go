package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// scheduleListener observes trigger notifications from one dedicated writer session.
type scheduleListener struct {
	// writer executes the tested mutations and sends a transaction barrier.
	writer *pgx.Conn
	// listener receives notifications committed by the writer.
	listener *pgx.Conn
}

// newScheduleListener subscribes before performing mutations in the isolated schema.
func newScheduleListener(t *testing.T, s *Store) scheduleListener {
	t.Helper()
	connect := func() *pgx.Conn {
		conn, err := pgx.ConnectConfig(t.Context(), s.db.Config().ConnConfig)
		require.NoError(t, err)
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), connectionCloseTimeout)
			defer cancel()
			require.NoError(t, conn.Close(ctx))
		})
		return conn
	}
	observer := scheduleListener{writer: connect(), listener: connect()}
	_, err := observer.listener.Exec(t.Context(), `LISTEN echo_schedule`)
	require.NoError(t, err)
	return observer
}

// expectWake checks whether a committed mutation emits a schedule notification.
func (s scheduleListener) expectWake(t *testing.T, expected bool, query string, args ...any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	// PostgreSQL preserves notification order within a transaction. A distinct payload
	// provides a deterministic boundary even when the mutation emits no notification.
	const barrier = "test-schedule-barrier"
	err := pgx.BeginFunc(ctx, s.writer, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, query, args...); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `SELECT pg_notify('echo_schedule', $1)`, barrier)
		return err
	})
	require.NoError(t, err)

	count := 0
	for {
		n, err := s.listener.WaitForNotification(ctx)
		require.NoError(t, err)
		// LISTEN channels are database-wide; parallel isolated-schema tests may also notify.
		if n.PID != s.writer.PgConn().PID() {
			continue
		}
		if n.Payload == barrier {
			break
		}
		assert.Empty(t, n.Payload)
		count++
	}
	if expected {
		assert.Equal(t, 1, count)
		return
	}
	assert.Zero(t, count)
}

func TestSelectiveSignalWakeups(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	groupID := createGroup(t, s, "Wakeups")
	listener := newScheduleListener(t, s)
	const id = "00000000-0000-4000-8000-000000000001"
	const insert = `INSERT INTO signals (id, group_id, title, slug, expected_every_ns)
VALUES ($1, $2, 'Backup', 'backup', $3)`
	const ping = `UPDATE signal_state SET last_ping = $2 WHERE id = $1`
	now := time.Now().Truncate(time.Microsecond)

	// A waiting signal has no timer. Its first successful report must wake an idle leader.
	listener.expectWake(t, false, insert, id, groupID, time.Hour.Nanoseconds())
	listener.expectWake(t, true, ping, id, now)
	listener.expectWake(t, false, ping, id, now.Add(time.Minute))
	// Even a shorter exact deadline needs no wake when the retained check is earlier.
	listener.expectWake(t, false, ping, id, now.Add(30*time.Second))
	listener.expectWake(t, false, ping, id, now.Add(time.Minute))
	listener.expectWake(t, false, `UPDATE signals SET title = 'Renamed' WHERE id = $1`, id)
	listener.expectWake(t, true, `UPDATE signals SET expected_every_ns = $2 WHERE id = $1`, id, (30 * time.Minute).Nanoseconds())
	listener.expectWake(t, false, `UPDATE signals SET grace_period_ns = $2 WHERE id = $1`, id, time.Minute.Nanoseconds())
	listener.expectWake(t, false, `UPDATE signal_state SET alerting = true WHERE id = $1`, id)
	listener.expectWake(t, true, `UPDATE signal_state SET alerting = false WHERE id = $1`, id)

	// An earlier timed pause requires a wake; postponing or removing a deadline does not.
	listener.expectWake(t, true, `UPDATE signal_state SET pause_mode = 'timed', paused_at = $2, pause_until = $3 WHERE id = $1`, id, now, now.Add(5*time.Minute))
	listener.expectWake(t, false, `UPDATE signal_state SET pause_until = $2 WHERE id = $1`, id, now.Add(10*time.Minute))
	listener.expectWake(t, true, `UPDATE signal_state SET pause_until = $2 WHERE id = $1`, id, now.Add(2*time.Minute))
	listener.expectWake(t, false, `UPDATE signal_state SET pause_mode = 'manual', pause_until = NULL WHERE id = $1`, id)
	listener.expectWake(t, false, ping, id, now.Add(2*time.Minute))
	listener.expectWake(t, true, `UPDATE signal_state SET pause_mode = '', paused_at = NULL WHERE id = $1`, id)
	listener.expectWake(t, false, `DELETE FROM signals WHERE id = $1`, id)

	// Creating a signal with a first report or an explicit start introduces a deadline immediately.
	listener.expectWake(t, false, insert, id, groupID, time.Hour.Nanoseconds())
	listener.expectWake(t, true, ping, id, now)
	listener.expectWake(t, false, `DELETE FROM signals WHERE id = $1`, id)
	listener.expectWake(t, false, insert, id, groupID, time.Hour.Nanoseconds())
	listener.expectWake(t, true, `UPDATE signal_state SET armed_at = $2 WHERE id = $1`, id, now)

	// Cron reports often keep the same deadline until the next scheduled occurrence.
	listener.expectWake(t, false, `UPDATE signals SET cron = '0 * * * *', timezone = 'UTC', expected_every_ns = 0 WHERE id = $1`, id)
	listener.expectWake(t, true, `UPDATE signal_state SET cron_due = $2 WHERE id = $1`, id, now.Add(time.Hour))
	listener.expectWake(t, false, `UPDATE signal_state SET cron_due = $2 WHERE id = $1`, id, now.Add(2*time.Hour))
	listener.expectWake(t, true, `UPDATE signal_state SET cron_due = $2 WHERE id = $1`, id, now.Add(30*time.Minute))
	listener.expectWake(t, false, `UPDATE signal_state SET pause_mode = 'timed', paused_at = $2, pause_until = $3 WHERE id = $1`, id, now, now.Add(time.Hour))
	listener.expectWake(t, true, `UPDATE signal_state SET pause_mode = '', paused_at = NULL, pause_until = NULL WHERE id = $1`, id)
}

func TestSelectiveExecutionWakeups(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	groupID := createGroup(t, s, "Executions")
	listener := newScheduleListener(t, s)
	const id = "00000000-0000-4000-8000-000000000002"
	const insert = `INSERT INTO signal_runs (signal_id, started_at, outcome, deadline, warning_deadline)
VALUES ($1, $2, 'running', $3, $4)`
	const remove = `DELETE FROM signal_runs WHERE signal_id = $1`
	now := time.Now().Truncate(time.Microsecond)
	listener.expectWake(t, false, `INSERT INTO signals (id, group_id, title, slug, expected_every_ns) VALUES ($1, $2, 'Backup', 'backup', $3)`, id, groupID, time.Hour.Nanoseconds())
	listener.expectWake(t, false, `INSERT INTO signal_runs (signal_id, finished_at, outcome) VALUES ($1, $2, 'success')`, id, now)
	listener.expectWake(t, false, remove, id)
	listener.expectWake(t, false, insert, id, now, nil, nil)
	listener.expectWake(t, true, `UPDATE signal_runs SET deadline = $2 WHERE signal_id = $1`, id, now.Add(time.Hour))
	listener.expectWake(t, true, `UPDATE signal_runs SET warning_deadline = $2 WHERE signal_id = $1`, id, now.Add(5*time.Minute))
	listener.expectWake(t, false, `UPDATE signal_runs SET deadline = $2 WHERE signal_id = $1`, id, now.Add(30*time.Minute))
	listener.expectWake(t, false, `UPDATE signal_runs SET warned_at = $2 WHERE signal_id = $1`, id, now.Add(5*time.Minute))
	listener.expectWake(t, true, `UPDATE signal_runs SET heartbeat_deadline = $2 WHERE signal_id = $1`, id, now.Add(10*time.Minute))
	listener.expectWake(t, false, `UPDATE signal_runs SET heartbeat_deadline = $2 WHERE signal_id = $1`, id, now.Add(15*time.Minute))
	listener.expectWake(t, true, `UPDATE signal_runs SET progress_deadline = $2 WHERE signal_id = $1`, id, now.Add(8*time.Minute))
	listener.expectWake(t, false, `UPDATE signal_runs SET progress_deadline = NULL WHERE signal_id = $1`, id)
	listener.expectWake(t, false, `UPDATE signal_runs SET finished_at = $2, outcome = 'success' WHERE signal_id = $1`, id, now.Add(6*time.Minute))
	listener.expectWake(t, false, remove, id)
	listener.expectWake(t, true, insert, id, now, now.Add(time.Hour), now.Add(5*time.Minute))

	// A signal with no schedule deadline can still have suspended execution deadlines.
	listener.expectWake(t, false, `UPDATE signal_state SET pause_mode = 'manual', paused_at = $2 WHERE id = $1`, id, now)
	listener.expectWake(t, true, `UPDATE signal_state SET pause_mode = '', paused_at = NULL WHERE id = $1`, id)
	listener.expectWake(t, false, remove, id)

	// A rolled-back earlier deadline must not emit a notification.
	tx, err := listener.writer.Begin(t.Context())
	require.NoError(t, err)
	_, err = tx.Exec(t.Context(), insert, id, now, now.Add(time.Hour), nil)
	require.NoError(t, err)
	require.NoError(t, tx.Rollback(t.Context()))
	listener.expectWake(t, false, `SELECT 1`)
}
