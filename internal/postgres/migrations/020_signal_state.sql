-- Keep configuration indexes independent of high-frequency runtime updates.
-- The two schedule inputs are maintained exclusively by the configuration trigger;
-- the generated deadline remains indexable without joining the configuration table.
CREATE TABLE signal_state (
    id text PRIMARY KEY REFERENCES signals (id) ON DELETE CASCADE,
    schedule_every_ns bigint NOT NULL CHECK (schedule_every_ns >= 0),
    schedule_grace_ns bigint NOT NULL CHECK (schedule_grace_ns >= 0),
    armed_at timestamptz,
    cron_due timestamptz,
    last_ping timestamptz,
    schedule_anchor timestamptz,
    alerting boolean NOT NULL DEFAULT false,
    history_since timestamptz,
    missing_since timestamptz,
    last_failure_at timestamptz,
    failure_reason text NOT NULL DEFAULT '',
    pause_mode text NOT NULL DEFAULT '' CHECK (pause_mode IN ('', 'manual', 'ping', 'timed')),
    paused_at timestamptz,
    pause_until timestamptz,
    schedule_deadline timestamptz GENERATED ALWAYS AS (
        (
            CASE
                WHEN schedule_every_ns = 0 THEN cron_due AT TIME ZONE 'UTC'
                ELSE (coalesce(schedule_anchor, last_ping, armed_at) AT TIME ZONE 'UTC')
                    + (schedule_every_ns::float8 / 1000) * interval '1 microsecond'
            END
            + (schedule_grace_ns::float8 / 1000) * interval '1 microsecond'
        ) AT TIME ZONE 'UTC'
    ) STORED,
    CHECK (NOT alerting OR last_ping IS NOT NULL OR armed_at IS NOT NULL),
    CHECK (
        (pause_mode = '') = (paused_at IS NULL)
        AND (pause_mode = 'timed') = (pause_until IS NOT NULL)
        AND (pause_until IS NULL OR pause_until > paused_at)
    )
);

-- Copy existing state before installing history and wakeup triggers, so the
-- migration does not emit duplicate monitoring-start events or notifications.
INSERT INTO signal_state (
    id, schedule_every_ns, schedule_grace_ns, armed_at, cron_due, last_ping,
    schedule_anchor, alerting, history_since, missing_since, last_failure_at,
    failure_reason, pause_mode, paused_at, pause_until
)
SELECT id, expected_every_ns, grace_period_ns, armed_at, cron_due, last_ping,
    schedule_anchor, alerting, history_since, missing_since, last_failure_at,
    failure_reason, pause_mode, paused_at, pause_until
FROM signals;

CREATE INDEX signal_state_schedule_deadline ON signal_state (schedule_deadline, id)
WHERE NOT alerting AND pause_mode = '' AND schedule_deadline IS NOT NULL;
CREATE INDEX signal_state_pause_deadline ON signal_state (pause_until)
WHERE pause_mode = 'timed';

DROP TRIGGER initialize_signal_history ON signals;
DROP TRIGGER record_monitoring_start ON signals;
DROP TRIGGER signal_schedule_changed ON signals;

ALTER TABLE signals
    DROP COLUMN schedule_deadline,
    DROP COLUMN armed_at,
    DROP COLUMN cron_due,
    DROP COLUMN last_ping,
    DROP COLUMN schedule_anchor,
    DROP COLUMN alerting,
    DROP COLUMN history_since,
    DROP COLUMN missing_since,
    DROP COLUMN last_failure_at,
    DROP COLUMN failure_reason,
    DROP COLUMN pause_mode,
    DROP COLUMN paused_at,
    DROP COLUMN pause_until;

CREATE TRIGGER initialize_signal_history
BEFORE INSERT OR UPDATE ON signal_state
FOR EACH ROW EXECUTE FUNCTION initialize_signal_history();
CREATE TRIGGER record_monitoring_start
AFTER INSERT OR UPDATE ON signal_state
FOR EACH ROW EXECUTE FUNCTION record_monitoring_start();
CREATE TRIGGER signal_schedule_changed
AFTER INSERT OR UPDATE ON signal_state
FOR EACH ROW EXECUTE FUNCTION wake_echo_signal_schedule();

-- Configuration mutations hold the parent row lock before updating state.
-- Ordinary reports never execute this trigger or update the configuration row.
CREATE FUNCTION sync_signal_schedule_inputs()
RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO signal_state (id, schedule_every_ns, schedule_grace_ns)
        VALUES (NEW.id, NEW.expected_every_ns, NEW.grace_period_ns);
    ELSIF (NEW.expected_every_ns, NEW.grace_period_ns) IS DISTINCT FROM
          (OLD.expected_every_ns, OLD.grace_period_ns) THEN
        UPDATE signal_state
        SET schedule_every_ns = NEW.expected_every_ns,
            schedule_grace_ns = NEW.grace_period_ns
        WHERE id = NEW.id;
    END IF;
    RETURN NULL;
END;
$$;
CREATE TRIGGER sync_signal_schedule_inputs
AFTER INSERT OR UPDATE OF expected_every_ns, grace_period_ns ON signals
FOR EACH ROW EXECUTE FUNCTION sync_signal_schedule_inputs();

-- State must exist at commit, even for direct SQL configuration inserts.
-- The reverse FK is deferred because the insert trigger creates the state row.
ALTER TABLE signals ADD CONSTRAINT signals_state_required
FOREIGN KEY (id) REFERENCES signal_state (id) DEFERRABLE INITIALLY DEFERRED;

CREATE OR REPLACE FUNCTION record_notification_cancellation()
RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    UPDATE notification_deliveries
    SET status = 'cancelled', finished_at = clock_timestamp(), updated_at = clock_timestamp(),
        last_error = CASE WHEN EXISTS (
            SELECT 1 FROM signal_events e JOIN signal_state s ON s.id = e.signal_id
            WHERE e.id = OLD.event_id AND s.pause_mode <> ''
        ) THEN 'Signal paused' ELSE 'Receiver muted, removed or no longer in scope' END
    WHERE event_id = OLD.event_id AND receiver_id = OLD.receiver_id
      AND status IN ('pending', 'retrying');
    RETURN NULL;
END;
$$;
