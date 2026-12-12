-- Run only on a disposable populated benchmark database.
\set ON_ERROR_STOP on
\pset pager off
SELECT signal_id AS probe FROM signal_runs WHERE run_id IS NULL ORDER BY id LIMIT 1 \gset
\echo Probe signal: :probe
SELECT count(*) AS runs, count(DISTINCT signal_id) AS signals FROM signal_runs;
SELECT relname, n_live_tup, n_dead_tup, last_analyze, last_autoanalyze
FROM pg_stat_user_tables WHERE relname = 'signal_runs';
PREPARE eligibility_old(text) AS
SELECT NOT EXISTS (
    SELECT 1
    FROM signal_runs
    WHERE signal_id = $1
      AND outcome = 'running'
) AND coalesce((
    SELECT outcome IN ('success', 'failed')
    FROM signal_runs
    WHERE signal_id = $1 AND run_id IS NULL
    ORDER BY id DESC LIMIT 1
), true);
PREPARE eligibility_new(text) AS
SELECT NOT EXISTS (
    SELECT 1
    FROM signal_runs
    WHERE signal_id = $1
      AND outcome = 'running'
) AND coalesce((
    SELECT outcome IN ('success', 'failed')
    FROM signal_runs
    WHERE signal_id BETWEEN $1 AND $1
      AND run_id IS NULL
    ORDER BY signal_id, id DESC
    LIMIT 1
), true);

SET plan_cache_mode = force_generic_plan;
\echo Original (force_generic_plan)
EXPLAIN (ANALYZE, BUFFERS, SETTINGS) EXECUTE eligibility_old(:'probe');
\echo Candidate (force_generic_plan)
EXPLAIN (ANALYZE, BUFFERS, SETTINGS) EXECUTE eligibility_new(:'probe');

SET plan_cache_mode = force_custom_plan;
\echo Original (force_custom_plan)
EXPLAIN (ANALYZE, BUFFERS, SETTINGS) EXECUTE eligibility_old(:'probe');
\echo Candidate (force_custom_plan)
EXPLAIN (ANALYZE, BUFFERS, SETTINGS) EXECUTE eligibility_new(:'probe');

\echo Refresh table statistics
ANALYZE signal_runs;

SET plan_cache_mode = force_generic_plan;
\echo Original (force_generic_plan)
EXPLAIN (ANALYZE, BUFFERS, SETTINGS) EXECUTE eligibility_old(:'probe');
\echo Candidate (force_generic_plan)
EXPLAIN (ANALYZE, BUFFERS, SETTINGS) EXECUTE eligibility_new(:'probe');

SET plan_cache_mode = force_custom_plan;
\echo Original (force_custom_plan)
EXPLAIN (ANALYZE, BUFFERS, SETTINGS) EXECUTE eligibility_old(:'probe');
\echo Candidate (force_custom_plan)
EXPLAIN (ANALYZE, BUFFERS, SETTINGS) EXECUTE eligibility_new(:'probe');

DEALLOCATE eligibility_old;
DEALLOCATE eligibility_new;
RESET plan_cache_mode;
