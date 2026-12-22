-- Match the maintenance policy before starting any ingestion replicas.
BEGIN;
UPDATE maintenance_status SET ping_capacity = :capacity WHERE singleton;
WITH seeded AS (
    UPDATE signal_state st SET ping_sequence = :history_per_signal
    FROM signals s JOIN groups g ON g.id = s.group_id
    WHERE st.id = s.id AND g.slug = 'benchmark'
    RETURNING st.id, st.last_ping
), numbered AS (
    SELECT s.id, mod(n - 1, coalesce(nullif(:capacity, 0), 9223372036854775807)) / 16 AS slot,
           n, s.last_ping - (:history_per_signal - n + 1) * interval '1 second' AS stamp,
           nextval('signal_events_id_seq') AS event_id
    FROM seeded s CROSS JOIN generate_series(
        greatest(1, :history_per_signal - coalesce(nullif(:capacity, 0), :history_per_signal) + 1),
        :history_per_signal
    ) n
)
INSERT INTO signal_pings (signal_id, slot, sequence, timestamps, event_ids)
SELECT id, slot, max(n), array_agg(stamp ORDER BY n), array_agg(event_id ORDER BY n)
FROM numbered GROUP BY 1, 2;
COMMIT;
ANALYZE signal_pings;
