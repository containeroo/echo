package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/protocol"
)

func TestStandaloneSuccessEligible(t *testing.T) {
	t.Parallel()

	now := time.Now()
	report := protocol.RunReport{Action: protocol.RunSuccess}
	t.Run("waiting or healthy", func(t *testing.T) {
		t.Parallel()
		state := reportState{}
		assert.True(t, standaloneSuccessEligible(&state, report, now))
		due := now.Add(time.Hour)
		state.due = &due
		assert.True(t, standaloneSuccessEligible(&state, report, now))
	})

	t.Run("missed deadline", func(t *testing.T) {
		t.Parallel()
		state := reportState{due: &now}
		assert.False(t, standaloneSuccessEligible(&state, report, now))
	})

	t.Run("alerting or paused", func(t *testing.T) {
		t.Parallel()
		state := reportState{alerting: true}
		assert.False(t, standaloneSuccessEligible(&state, report, now))
		state = reportState{pauseMode: signal.PauseUntilPing}
		assert.False(t, standaloneSuccessEligible(&state, report, now))
	})

	t.Run("correlated or non-success", func(t *testing.T) {
		t.Parallel()
		state := reportState{}
		assert.False(t, standaloneSuccessEligible(&state, protocol.RunReport{Action: protocol.RunSuccess, ID: runA}, now))
		assert.False(t, standaloneSuccessEligible(&state, protocol.RunReport{Action: protocol.RunStart}, now))
		assert.False(t, standaloneSuccessEligible(&state, protocol.RunReport{Action: protocol.RunFailure}, now))
	})
}

func TestStandaloneSuccess(t *testing.T) {
	t.Parallel()

	t.Run("authenticated cron ping preserves both histories", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Standalone success"))
		token, err := security.Generate()
		require.NoError(t, err)
		receiver := createReceiver(t, s, ctx, signal.Receiver{Name: "Ops", Kind: signal.ReceiverWebhook})
		m := createSignal(t, s, ctx, signal.SaveRequest{
			Title:            "Backup",
			PingAlias:        "standalone-backup",
			Secure:           true,
			PingTokenHash:    security.Digest(token),
			Cron:             "0 8 * * *",
			Timezone:         "Europe/Zurich",
			GracePeriod:      time.Hour,
			SuccessSummaries: true,
			Receivers:        []string{receiver.ID},
		})
		report, err := protocol.ParseRunReport("0", "")
		require.NoError(t, err)
		report.ExecutionSummary = "Backed up 42 files"
		require.ErrorIs(t, s.ReportExecution(ctx, m.PingAlias, "", report), signal.ErrUnauthorized)
		require.NoError(t, s.ReportExecution(ctx, m.PingAlias, token, report))
		require.NoError(t, s.Ping(ctx, m.ID, token))

		state, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Active, state.Status)
		require.NotNil(t, state.LastPing)
		require.NotNil(t, state.NextExpected)
		next, err := nextCronDue(signal.Schedule{Cron: m.Cron, Timezone: m.Timezone}, *state.LastPing)
		require.NoError(t, err)
		require.NotNil(t, next)
		assert.True(t, next.Equal(*state.NextExpected))

		history, err := s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		require.Len(t, history.Runs, 1)
		assert.EqualValues(t, 1, history.Statistics.Succeeded)
		assert.Zero(t, history.Statistics.Measured)
		var numericCompletions int
		for _, run := range history.Runs {
			assert.Nil(t, run.StartedAt)
			assert.Empty(t, run.RunID)
			if run.ExitCode != nil {
				numericCompletions++
				assert.Zero(t, *run.ExitCode)
				assert.Equal(t, report.ExecutionSummary, run.ExecutionSummary)
			}
		}
		assert.Equal(t, 1, numericCompletions)

		var kinds []string
		require.NoError(t, s.db.QueryRow(ctx, `SELECT array_agg(kind ORDER BY id) FROM signal_activity WHERE signal_id = $1`, m.ID).Scan(&kinds))
		assert.Equal(t, []string{"started", "ping", "ping"}, kinds)
		page, err := s.History(ctx, signal.HistoryQuery{Kind: signal.HistoryAll, SignalID: m.ID, Search: "42 files"})
		require.NoError(t, err)
		require.Len(t, page.Entries, 1)
		assert.Equal(t, signal.EventPing, page.Entries[0].Kind)
		assert.Equal(t, report.ExecutionSummary, page.Entries[0].ExecutionSummary)
		var queued int
		require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM deliveries WHERE receiver_id = $1`, receiver.ID).Scan(&queued))
		assert.Zero(t, queued)
	})

	t.Run("fast path stores only ordinary ping activity", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Fast path"))
		m := createSignal(t, s, ctx, signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour})
		for range 2 {
			require.NoError(t, pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
				state, err := loadReportState(ctx, tx, m.ID, false)
				if err != nil {
					return err
				}
				handled, err := tryStandaloneSuccess(ctx, tx, &state, protocol.RunReport{Action: protocol.RunSuccess}, time.Now().Truncate(time.Microsecond))
				assert.True(t, handled)
				return err
			}))
		}
		history, err := s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		assert.Empty(t, history.Runs)
		assert.Equal(t, []string{"ping", "ping"}, failureEventKinds(t, s, ctx, m.ID))
	})

	t.Run("retained implicit timeout prevents a late completion", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Implicit timeout"))
		m := createSignal(t, s, ctx, signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour, Limits: signal.ExecutionLimits{MaxRuntime: time.Minute}})
		reportRun(t, s, ctx, m.ID, "", "start", "")
		_, err := s.db.Exec(ctx, `UPDATE signal_runs SET started_at = now() - interval '2 minutes', deadline = now() - interval '1 minute' WHERE signal_id = $1`, m.ID)
		require.NoError(t, err)
		require.NoError(t, s.Ping(ctx, m.ID, ""))
		require.NoError(t, s.Ping(ctx, m.ID, ""))
		state, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Missing, state.Status)
		assert.Nil(t, state.LastPing)
		history, err := s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		require.Len(t, history.Runs, 1)
		assert.Equal(t, signal.RunTimedOut, history.Runs[0].Outcome)
		assert.Equal(t, []string{"missing"}, failureEventKinds(t, s, ctx, m.ID))

		// A correlated success restores health, but does not supersede the latest implicit timeout.
		reportRun(t, s, ctx, m.ID, "", "0", runA)
		state, err = s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Active, state.Status)
		require.NoError(t, s.Ping(ctx, m.ID, ""))
		history, err = s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		assert.Len(t, history.Runs, 2)
		assert.Equal(t, []string{"missing", "restored"}, failureEventKinds(t, s, ctx, m.ID))
	})

	t.Run("older active warning survives disabled limits", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Old active run"))
		m := createSignal(t, s, ctx, signal.SaveRequest{
			Title:         "Backup",
			ExpectedEvery: time.Hour,
			Limits: signal.ExecutionLimits{
				RuntimeWarning: time.Minute,
				MaxRuntime:     time.Hour,
			},
		})
		reportRun(t, s, ctx, m.ID, "", "start", runA)
		_, err := s.db.Exec(ctx, `UPDATE signals SET runtime_warning_ns = 0, max_runtime_ns = 0 WHERE id = $1`, m.ID)
		require.NoError(t, err)
		_, err = s.db.Exec(ctx, `UPDATE signal_runs SET started_at = now() - interval '2 minutes', warning_deadline = now() - interval '1 minute' WHERE signal_id = $1`, m.ID)
		require.NoError(t, err)
		require.NoError(t, s.Ping(ctx, m.ID, ""))
		var warnings, running int
		require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signal_activity WHERE signal_id = $1 AND kind = 'runtime_warning'`, m.ID).Scan(&warnings))
		require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signal_runs WHERE signal_id = $1 AND outcome = 'running' AND warned_at IS NOT NULL`, m.ID).Scan(&running))
		assert.Equal(t, 1, warnings)
		assert.Equal(t, 1, running)
		assert.Equal(t, []string{"ping"}, failureEventKinds(t, s, ctx, m.ID))
	})

	t.Run("batch failure rolls back all writes", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx := scoped(t, "admin", createGroup(t, s, "Batch rollback"))
		m := createSignal(t, s, ctx, signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour})
		_, err := s.db.Exec(ctx, `ALTER TABLE signal_pings ADD CONSTRAINT reject_ping CHECK (false)`)
		require.NoError(t, err)
		require.Error(t, s.Ping(ctx, m.ID, ""))

		state, err := s.Signal(ctx, m.ID)
		require.NoError(t, err)
		assert.Equal(t, signal.Waiting, state.Status)
		assert.Nil(t, state.LastPing)
		var runs, events int
		require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signal_runs WHERE signal_id = $1`, m.ID).Scan(&runs))
		require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM signal_activity WHERE signal_id = $1`, m.ID).Scan(&events))
		assert.Zero(t, runs)
		assert.Zero(t, events)

		_, err = s.db.Exec(ctx, `ALTER TABLE signal_pings DROP CONSTRAINT reject_ping`)
		require.NoError(t, err)
		require.NoError(t, s.Ping(ctx, m.ID, ""))
	})

	t.Run("start committed while ping waits is correlated", func(t *testing.T) {
		t.Parallel()
		s := testStore(t)
		ctx, cancel := context.WithTimeout(scoped(t, "admin", createGroup(t, s, "Concurrent start")), 20*time.Second)
		defer cancel()
		m := createSignal(t, s, ctx, signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour})
		tx, err := s.db.Begin(ctx)
		require.NoError(t, err)
		t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
		state, err := loadReportState(ctx, tx, m.ID, false)
		require.NoError(t, err)
		require.NoError(t, startRun(ctx, tx, &state, protocol.RunReport{Action: protocol.RunStart}, time.Now().Truncate(time.Microsecond)))
		var pid int32
		require.NoError(t, tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid))

		result := make(chan error, 1)
		go func() { result <- s.Ping(ctx, m.ID, "") }()
		// Verify the ping is already waiting on our transaction before making its start visible.
		require.Eventually(t, func() bool {
			var blocked bool
			err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid)))`, pid).Scan(&blocked)
			return err == nil && blocked
		}, 5*time.Second, 20*time.Millisecond)
		require.NoError(t, tx.Commit(ctx))
		select {
		case err := <-result:
			require.NoError(t, err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}

		history, err := s.ExecutionHistory(ctx, m.ID, "24h")
		require.NoError(t, err)
		require.Len(t, history.Runs, 1)
		assert.NotNil(t, history.Runs[0].StartedAt)
		assert.Equal(t, signal.RunSucceeded, history.Runs[0].Outcome)
		assert.EqualValues(t, 1, history.Statistics.Measured)
	})
}

func TestStandaloneRunEligibility(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Eligibility"))
	m := createSignal(t, s, ctx, signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour})
	other := createSignal(t, s, ctx, signal.SaveRequest{Title: "Other", ExpectedEvery: time.Hour})

	check := func(want bool) {
		t.Helper()
		require.NoError(t, pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
			_, err := loadReportState(ctx, tx, m.ID, false)
			if err != nil {
				return err
			}
			got, err := canRecordStandaloneSuccess(ctx, tx, m.ID)
			assert.Equal(t, want, got)
			return err
		}))
	}

	check(true)
	require.NoError(t, s.Ping(ctx, m.ID, ""))
	check(true)
	reportRun(t, s, ctx, other.ID, "", "start", runA)
	check(true)
	reportRun(t, s, ctx, m.ID, "", "start", runA)
	check(false)
	reportRun(t, s, ctx, m.ID, "", "0", runA)
	check(true)
	reportRun(t, s, ctx, m.ID, "", "start", "")
	check(false)
	reportRun(t, s, ctx, m.ID, "", "0", "")
	check(true)
}

func TestOrdinaryActivityDoesNotCreateRuns(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Ordinary activity"))
	m := createSignal(t, s, ctx, signal.SaveRequest{Title: "Backup", ExpectedEvery: time.Hour, FailureMessages: true})
	require.NoError(t, s.Ping(ctx, m.ID, ""))
	require.NoError(t, s.ReportExecution(ctx, m.ID, "", protocol.RunReport{Action: protocol.RunFailure, FailureMessage: "Disk full"}))
	require.NoError(t, s.Fail(ctx, m.ID, ""))
	require.NoError(t, s.Ping(ctx, m.ID, ""))
	history, err := s.ExecutionHistory(ctx, m.ID, "24h")
	require.NoError(t, err)
	assert.Empty(t, history.Runs)
	assert.Zero(t, history.Statistics.Total)
	var kinds []string
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT array_agg(kind ORDER BY id) FROM signal_activity
WHERE signal_id = $1 AND kind <> 'started'
`, m.ID).Scan(&kinds))
	assert.Equal(t, []string{"ping", "failure", "missing", "failure", "restored"}, kinds)
	page, err := s.History(ctx, signal.HistoryQuery{Kind: signal.HistoryLifecycle, SignalID: m.ID, Search: "Disk full"})
	require.NoError(t, err)
	require.Len(t, page.Entries, 2)
	assert.Equal(t, signal.EventMissing, page.Entries[0].Kind)
	assert.Equal(t, signal.EventFailure, page.Entries[1].Kind)
	assert.Equal(t, "Disk full", page.Entries[0].FailureMessage)
	assert.Equal(t, "Disk full", page.Entries[1].FailureMessage)
}
