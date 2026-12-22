-- Rotate the expired slots by signal rank so every signal gets exactly :expired
-- old pings and each round spreads them across the heap in UUID order.
WITH ranked AS (
    SELECT s.id, st.last_ping, row_number() OVER (ORDER BY s.id) AS position
    FROM signals s
    JOIN signal_state st ON st.id = s.id
    JOIN groups g ON g.id = s.group_id
    WHERE g.slug = 'benchmark'
)
INSERT INTO signal_events (signal_id, kind, occurred_at)
SELECT r.id, 'ping', r.last_ping - (:total - n) * interval '1 second'
       - CASE WHEN ((r.position * :expired + n) % :total) < :expired
              THEN interval '31 days' ELSE interval '0 days' END
FROM ranked r
CROSS JOIN generate_series(0, :total - 1) AS n
ORDER BY n, r.id;
