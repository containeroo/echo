-- Add illustrative ordinary activity to the disposable demo's real signals.
BEGIN;

INSERT INTO signal_events (signal_id, kind, occurred_at, reason)
SELECT s.id, 'ping', st.last_ping - n * interval '5 minutes', 'Successful ping'
FROM signals s JOIN signal_state st USING (id)
CROSS JOIN generate_series(1, 288) AS n
WHERE s.ping_alias = 'cluster-health' AND st.last_ping IS NOT NULL;

-- Each historical successful completion has a corresponding illustrative ping event.
INSERT INTO signal_events (signal_id, kind, occurred_at, reason)
SELECT r.signal_id, 'ping', r.finished_at, 'Successful execution'
FROM signal_runs r JOIN signals s ON s.id = r.signal_id
WHERE s.ping_alias = 'database-backup' AND r.outcome = 'success'
    AND r.finished_at < now() - interval '1 hour';

COMMIT;
