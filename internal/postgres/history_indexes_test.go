package postgres

import (
	"log/slog"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHistoryIndexes(t *testing.T) {
	t.Parallel()

	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "History indexes"))
	m := createSignal(t, s, ctx, signal.Record{Title: "Backup", ExpectedEvery: time.Hour})

	// Recreate the previous indexes and verify that the upgrade preserves all existing runs.
	_, err := s.db.Exec(ctx, `
DROP INDEX signal_runs_correlated_unique;
ALTER TABLE signal_runs ADD CONSTRAINT signal_runs_signal_id_run_id_key UNIQUE (signal_id, run_id);
CREATE INDEX signal_runs_deadline ON signal_runs (deadline, signal_id)
WHERE outcome = 'running' AND deadline IS NOT NULL;
DELETE FROM echo_schema_migrations WHERE version = 17;
`)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `
INSERT INTO signal_runs (signal_id, finished_at, outcome)
VALUES ($1, now(), 'success'), ($1, now(), 'success')
`, m.ID)
	require.NoError(t, err)
	reportRun(t, s, ctx, m.ID, "", "0", runA)
	reportRun(t, s, ctx, m.ID, "", "start", runB)
	require.NoError(t, s.Migrate(ctx, slog.Default()))
	require.NoError(t, s.Migrate(ctx, slog.Default()))

	// Multiple uncorrelated completions remain valid; a retained explicit ID stays unique.
	require.NoError(t, s.Ping(ctx, m.ID, ""))
	reportRun(t, s, ctx, m.ID, "", "0", runA)
	reportRun(t, s, ctx, m.ID, "", "0", runB)
	_, err = s.db.Exec(ctx, `
INSERT INTO signal_runs (signal_id, run_id, finished_at, outcome)
VALUES ($1, $2::uuid, now(), 'success')
`, m.ID, runA)
	var violation *pgconn.PgError
	require.ErrorAs(t, err, &violation)
	assert.Equal(t, "23505", violation.Code)
	assert.Equal(t, "signal_runs_correlated_unique", violation.ConstraintName)

	history, err := s.ExecutionHistory(ctx, m.ID, "24h")
	require.NoError(t, err)
	assert.Len(t, history.Runs, 4)
	assert.EqualValues(t, 4, history.Statistics.Total)
	assert.EqualValues(t, 4, history.Statistics.Succeeded)
	assert.EqualValues(t, 1, history.Statistics.Measured)

	var obsolete, replacement bool
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT to_regclass('signal_runs_deadline') IS NOT NULL,
       to_regclass('signal_runs_correlated_unique') IS NOT NULL
`).Scan(&obsolete, &replacement))
	assert.False(t, obsolete)
	assert.True(t, replacement)
}
