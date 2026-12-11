-- An existing timer remains safe when a deadline is postponed or removed.
-- Notify only when the earliest eligible deadline of a row is introduced or advanced.
CREATE FUNCTION wake_echo_signal_schedule()
RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    old_deadline timestamptz;
    new_deadline timestamptz;
BEGIN
    IF TG_OP = 'UPDATE' THEN
        -- Resumption can expose previously suspended execution deadlines, independently of the schedule.
        IF OLD.pause_mode <> '' AND NEW.pause_mode = '' THEN
            PERFORM pg_notify('echo_schedule', '');
            RETURN NULL;
        END IF;

        old_deadline := CASE
            WHEN OLD.pause_mode = 'timed' THEN OLD.pause_until
            WHEN OLD.pause_mode = '' AND NOT OLD.alerting THEN OLD.schedule_deadline
        END;
    END IF;

    new_deadline := CASE
        WHEN NEW.pause_mode = 'timed' THEN NEW.pause_until
        WHEN NEW.pause_mode = '' AND NOT NEW.alerting THEN NEW.schedule_deadline
    END;

    IF new_deadline IS NOT NULL AND (old_deadline IS NULL OR new_deadline < old_deadline) THEN
        PERFORM pg_notify('echo_schedule', '');
    END IF;
    RETURN NULL;
END;
$$;

-- Compare execution deadlines without querying the parent signal on the report path.
-- Changes to paused runs may conservatively wake the scheduler; resumption is handled above.
CREATE FUNCTION wake_echo_run_schedule()
RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    old_deadline timestamptz;
    new_deadline timestamptz;
BEGIN
    IF NEW.outcome <> 'running' THEN
        RETURN NULL;
    END IF;

    new_deadline := least(NEW.deadline, NEW.heartbeat_deadline, NEW.progress_deadline,
        CASE WHEN NEW.warned_at IS NULL THEN NEW.warning_deadline END);
    IF new_deadline IS NULL THEN
        RETURN NULL;
    END IF;

    IF TG_OP = 'UPDATE' THEN
        IF OLD.outcome = 'running' AND OLD.signal_id = NEW.signal_id THEN
            old_deadline := least(OLD.deadline, OLD.heartbeat_deadline, OLD.progress_deadline,
                CASE WHEN OLD.warned_at IS NULL THEN OLD.warning_deadline END);
        END IF;
    END IF;

    IF old_deadline IS NULL OR new_deadline < old_deadline THEN
        PERFORM pg_notify('echo_schedule', '');
    END IF;
    RETURN NULL;
END;
$$;

-- Deletions cannot introduce earlier deadlines. Delivery triggers retain their existing behaviour.
DROP TRIGGER signal_schedule_changed ON signals;
CREATE TRIGGER signal_schedule_changed
AFTER INSERT OR UPDATE ON signals
FOR EACH ROW EXECUTE FUNCTION wake_echo_signal_schedule();

DROP TRIGGER run_schedule_changed ON signal_runs;
CREATE TRIGGER run_schedule_changed
AFTER INSERT OR UPDATE ON signal_runs
FOR EACH ROW EXECUTE FUNCTION wake_echo_run_schedule();
