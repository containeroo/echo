-- The maintenance role owns the policy shared by all ingestion replicas.
-- Start uncapped so upgrades preserve data until the configured limit is known.
ALTER TABLE maintenance_status
    ADD COLUMN ping_capacity integer NOT NULL DEFAULT 0 CHECK (ping_capacity >= 0),
    ADD COLUMN ping_age_signal uuid,
    ADD COLUMN ping_age_slot bigint;
ALTER TABLE signal_state ADD COLUMN ping_sequence bigint NOT NULL DEFAULT 0;
CREATE TABLE signal_pings (
    signal_id uuid NOT NULL REFERENCES signals(id) ON DELETE CASCADE,
    slot bigint NOT NULL CHECK (slot >= 0),
    sequence bigint NOT NULL CHECK (sequence > 0),
    timestamps timestamptz[] NOT NULL CHECK (cardinality(timestamps) BETWEEN 1 AND 16),
    event_ids bigint[] NOT NULL CHECK (cardinality(event_ids) = cardinality(timestamps)),
    PRIMARY KEY (signal_id, slot)
) WITH (fillfactor = 75);

-- Keep execution details and notification targets in the event table.
WITH moved AS (
    DELETE FROM signal_events e
    WHERE kind = 'ping' AND execution_summary = ''
      AND NOT EXISTS (SELECT FROM deliveries WHERE event_id = e.id)
      AND NOT EXISTS (SELECT FROM notification_deliveries WHERE event_id = e.id)
    RETURNING signal_id, occurred_at, id
), numbered AS (
    SELECT *, row_number() OVER (PARTITION BY signal_id ORDER BY occurred_at, id) AS n
    FROM moved
)
INSERT INTO signal_pings
SELECT signal_id, (n - 1) / 16, max(n),
       array_agg(occurred_at ORDER BY n), array_agg(id ORDER BY n)
FROM numbered GROUP BY 1, 2;

UPDATE signal_state s SET ping_sequence = h.head
FROM (SELECT signal_id, max(sequence) AS head FROM signal_pings GROUP BY signal_id) h
WHERE s.id = h.signal_id;

-- Skip signals that only have ring history during detailed-event cleanup.
CREATE INDEX signal_events_detailed_pings ON signal_events (signal_id, occurred_at DESC, id DESC)
WHERE kind = 'ping';

-- Reuse the event identity sequence for stable existing timeline cursors.
CREATE VIEW signal_activity AS
SELECT signal_id, id, occurred_at, kind, reason, failure_message, execution_summary, outage_start
FROM signal_events
UNION ALL
SELECT p.signal_id, item.id, item.at, 'ping', '', '', '', NULL::timestamptz
FROM signal_pings p CROSS JOIN LATERAL unnest(p.event_ids, p.timestamps) item(id, at);

-- Run after initialize_signal_history (alphabetical trigger order) but before
-- UPDATE RETURNING allocates IDs for the first batch of ordinary pings.
CREATE OR REPLACE FUNCTION record_monitoring_start() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    INSERT INTO signal_events (signal_id, kind, occurred_at, reason)
    VALUES (NEW.id, 'started', NEW.history_since,
        CASE WHEN NEW.alerting THEN 'First failure'
             WHEN NEW.last_ping IS NOT NULL THEN 'First ping'
             WHEN NEW.schedule_anchor IS NOT NULL THEN 'First execution start'
             ELSE 'Start immediately' END);
    RETURN NEW;
END;
$$;

CREATE OR REPLACE TRIGGER record_monitoring_start
BEFORE UPDATE ON signal_state
FOR EACH ROW
WHEN (OLD.history_since IS NULL AND NEW.history_since IS NOT NULL)
EXECUTE FUNCTION record_monitoring_start();
