-- Synthetic execution history for the disposable screenshot database only.
BEGIN;

-- Give the initial successful report a representative measured runtime.
INSERT INTO signal_runs (signal_id, run_id, started_at, finished_at, exit_code, outcome)
SELECT id, gen_random_uuid(), last_ping - interval '270 seconds', last_ping, 0, 'success'
FROM signals JOIN signal_state USING (id) WHERE ping_alias = 'database-backup' AND last_ping IS NOT NULL;

-- Add prior daily completions without waiting for real jobs or sending notifications.
WITH sample(days_ago, runtime_seconds, exit_code) AS (
    VALUES
        (1, 258, 0), (2, 186, 1), (3, 288, 0), (4, 246, 0),
        (5, 306, 0), (6, 258, 0), (7, 282, 0), (8, 270, 0),
        (9, 246, 0), (10, 288, 0), (11, 258, 0), (12, 276, 0), (13, 252, 0)
), completions AS (
    SELECT s.id, st.last_ping - make_interval(days => sample.days_ago) AS finished_at,
        sample.runtime_seconds, sample.exit_code
    FROM signals s JOIN signal_state st ON st.id = s.id CROSS JOIN sample
    WHERE s.ping_alias = 'database-backup'
)
INSERT INTO signal_runs (signal_id, run_id, started_at, finished_at, exit_code, outcome, failure_message)
SELECT id, gen_random_uuid(), finished_at - make_interval(secs => runtime_seconds),
    finished_at, exit_code, CASE WHEN exit_code = 0 THEN 'success' ELSE 'failed' END,
    CASE WHEN exit_code = 0 THEN '' ELSE 'Backup aborted: insufficient space on destination filesystem.' END
FROM completions
ORDER BY finished_at;

COMMIT;
