-- Seed successful standalone runs and their corresponding ping events in the disposable fixture.
-- Use round-robin insertion order so run IDs are interleaved between signals, as with live traffic.
BEGIN;
INSERT INTO signal_runs (signal_id, finished_at, outcome)
SELECT s.id, s.last_ping - (:history_per_signal::integer - n + 1) * interval '1 second', 'success'
FROM signals s
JOIN groups g ON g.id = s.group_id
CROSS JOIN generate_series(1, :history_per_signal::integer) AS n
WHERE g.slug = 'benchmark'
ORDER BY n, s.id;

INSERT INTO signal_events (signal_id, kind, occurred_at)
SELECT s.id, 'ping', s.last_ping - (:history_per_signal::integer - n + 1) * interval '1 second'
FROM signals s
JOIN groups g ON g.id = s.group_id
CROSS JOIN generate_series(1, :history_per_signal::integer) AS n
WHERE g.slug = 'benchmark'
ORDER BY n, s.id;
COMMIT;
