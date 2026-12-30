-- Callers hold the maintenance lock and update the policy in the same transaction.
CREATE FUNCTION resize_ping_history(new_limit integer) RETURNS void
LANGUAGE plpgsql AS $$
DECLARE
    chunk_size CONSTANT integer := 16;
    capacity CONSTANT bigint := coalesce(nullif(new_limit, 0)::bigint, 9223372036854775807);
BEGIN
    LOCK TABLE signal_state, signal_pings IN SHARE ROW EXCLUSIVE MODE;

    -- Count back from the sequence head so the next write lands in the correct slot.
    WITH removed AS (
        DELETE FROM signal_pings RETURNING signal_id, timestamps, event_ids
    ), ranked AS (
        SELECT p.signal_id, item.at, item.id, s.ping_sequence,
               row_number() OVER (PARTITION BY p.signal_id ORDER BY item.at DESC, item.id DESC) AS age
        FROM removed p
        JOIN signal_state s ON s.id = p.signal_id
        CROSS JOIN LATERAL unnest(p.timestamps, p.event_ids) item(at, id)
    ), retained AS (
        SELECT *, ping_sequence - age + 1 AS n
        FROM ranked WHERE age <= capacity
    )
    INSERT INTO signal_pings (signal_id, slot, sequence, timestamps, event_ids)
    SELECT signal_id, mod(n - 1, capacity) / chunk_size,
           max(n), array_agg(at ORDER BY n), array_agg(id ORDER BY n)
    FROM retained GROUP BY 1, 2;
END;
$$;

DO $$
BEGIN
    -- Use the same lock order as maintenance startup.
    PERFORM pg_advisory_xact_lock(1846375901, 'maintenance_status'::regclass::oid::int);
    PERFORM 1 FROM maintenance_status
    WHERE singleton AND ping_capacity = 1000 AND ping_revision = 0
    FOR UPDATE;
    IF NOT FOUND THEN
        RETURN;
    END IF;

    PERFORM resize_ping_history(2000);
    UPDATE maintenance_status
    SET ping_capacity = 2000, ping_revision = 1,
        ping_age_signal = NULL, ping_age_slot = NULL
    WHERE singleton;
END;
$$;
