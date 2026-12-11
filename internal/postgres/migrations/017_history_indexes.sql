-- Uncorrelated reports have no run ID and need no entry in the correlation index.
-- Build the replacement before dropping the original uniqueness constraint.
CREATE UNIQUE INDEX signal_runs_correlated_unique ON signal_runs (signal_id, run_id)
WHERE run_id IS NOT NULL;
ALTER TABLE signal_runs DROP CONSTRAINT signal_runs_signal_id_run_id_key;

-- The combined hard-deadline index from migration 010 serves all runtime deadlines.
DROP INDEX signal_runs_deadline;
