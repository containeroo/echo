-- Seed ordinary ping history in round-robin order using the migrated schema.
\if :{?history_age_days}
\else
\set history_age_days 0
\endif
BEGIN;
INSERT INTO signal_events (signal_id, kind, occurred_at)
SELECT s.id, 'ping', st.last_ping - :history_age_days::integer * interval '1 day'
       - (:history_per_signal::integer - n + 1) * interval '1 second'
FROM signals s
JOIN signal_state st ON st.id = s.id
JOIN groups g ON g.id = s.group_id
CROSS JOIN generate_series(1, :history_per_signal::integer) AS n
WHERE g.slug = 'benchmark'
ORDER BY n, s.id;
COMMIT;
