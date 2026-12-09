ALTER TABLE signals ADD COLUMN pause_mode text NOT NULL DEFAULT ''
    CHECK (pause_mode IN ('', 'manual', 'ping', 'timed'));
ALTER TABLE signals ADD COLUMN paused_at timestamptz;
ALTER TABLE signals ADD COLUMN pause_until timestamptz;
ALTER TABLE signals ADD CONSTRAINT signals_pause_state CHECK (
    (pause_mode = '') = (paused_at IS NULL)
    AND (pause_mode = 'timed') = (pause_until IS NOT NULL)
    AND (pause_until IS NULL OR pause_until > paused_at)
);
CREATE INDEX signals_pause_deadline ON signals (pause_until) WHERE pause_mode = 'timed';

-- Preserve excluded monitoring intervals independently of operational event retention.
CREATE TABLE signal_pauses (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    signal_id text NOT NULL REFERENCES signals ON DELETE CASCADE,
    started_at timestamptz NOT NULL,
    ended_at timestamptz,
    CHECK (ended_at IS NULL OR ended_at >= started_at)
);
CREATE UNIQUE INDEX signal_pauses_open ON signal_pauses (signal_id) WHERE ended_at IS NULL;
CREATE INDEX signal_pauses_history ON signal_pauses (signal_id, started_at);
CREATE INDEX signal_pauses_retention ON signal_pauses (ended_at) WHERE ended_at IS NOT NULL;

ALTER TABLE signal_events DROP CONSTRAINT signal_events_kind_check;
ALTER TABLE signal_events ADD CONSTRAINT signal_events_kind_check
    CHECK (kind IN ('ping', 'missing', 'restored', 'started', 'failure', 'paused', 'resumed'));

-- Preserve the actual reason for cancellation when monitoring is suspended.
CREATE OR REPLACE FUNCTION record_notification_cancellation()
RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    UPDATE notification_deliveries
    SET status = 'cancelled', finished_at = clock_timestamp(), updated_at = clock_timestamp(),
        last_error = CASE WHEN EXISTS (
            SELECT 1 FROM signal_events e JOIN signals s ON s.id = e.signal_id
            WHERE e.id = OLD.event_id AND s.pause_mode <> ''
        ) THEN 'Signal paused' ELSE 'Receiver muted, removed or no longer in scope' END
    WHERE event_id = OLD.event_id AND receiver_id = OLD.receiver_id
      AND status IN ('pending', 'retrying');
    RETURN NULL;
END;
$$;
