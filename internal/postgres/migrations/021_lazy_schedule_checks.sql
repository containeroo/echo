-- Keep exact deadlines for lifecycle decisions, but index conservative check times.
-- Healthy reports can postpone an exact deadline without rewriting its index entry.
ALTER TABLE signal_state ADD COLUMN next_check_at timestamptz;
DROP INDEX signal_state_schedule_deadline;

-- Initialize the new field without replaying monitoring-start or wakeup triggers.
ALTER TABLE signal_state DISABLE TRIGGER initialize_signal_history;
ALTER TABLE signal_state DISABLE TRIGGER record_monitoring_start;
ALTER TABLE signal_state DISABLE TRIGGER signal_schedule_changed;
UPDATE signal_state
SET next_check_at = schedule_deadline
WHERE NOT alerting AND pause_mode = '' AND schedule_deadline IS NOT NULL;
ALTER TABLE signal_state ENABLE TRIGGER initialize_signal_history;
ALTER TABLE signal_state ENABLE TRIGGER record_monitoring_start;
ALTER TABLE signal_state ENABLE TRIGGER signal_schedule_changed;

ALTER TABLE signal_state
    ADD CONSTRAINT signal_state_check_eligibility CHECK (
        (next_check_at IS NOT NULL) = (NOT alerting AND pause_mode = '' AND schedule_deadline IS NOT NULL)
    ),
    ADD CONSTRAINT signal_state_check_not_late CHECK (next_check_at <= schedule_deadline),
    SET (fillfactor = 80);

CREATE INDEX signal_state_next_check ON signal_state (next_check_at, id)
WHERE next_check_at IS NOT NULL;

-- A BEFORE trigger cannot read the new stored generated column. Repeat its
-- UTC arithmetic here; the constraints above guard against a late check.
CREATE FUNCTION maintain_signal_check()
RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    exact_deadline timestamptz;
BEGIN
    IF NEW.alerting OR NEW.pause_mode <> '' THEN
        NEW.next_check_at := NULL;
        RETURN NEW;
    END IF;

    exact_deadline := (
        CASE
            WHEN NEW.schedule_every_ns = 0 THEN NEW.cron_due AT TIME ZONE 'UTC'
            ELSE (coalesce(NEW.schedule_anchor, NEW.last_ping, NEW.armed_at) AT TIME ZONE 'UTC')
                + (NEW.schedule_every_ns::float8 / 1000) * interval '1 microsecond'
        END
        + (NEW.schedule_grace_ns::float8 / 1000) * interval '1 microsecond'
    ) AT TIME ZONE 'UTC';

    IF exact_deadline IS NULL THEN
        NEW.next_check_at := NULL;
        RETURN NEW;
    END IF;

    -- LEAST ignores NULL in PostgreSQL, so a newly armed signal gets its exact
    -- deadline. Ordinary reports preserve an existing earlier check; a scheduler
    -- refresh explicitly supplies the new check time while holding the parent lock.
    NEW.next_check_at := least(NEW.next_check_at, exact_deadline);
    RETURN NEW;
END;
$$;
CREATE TRIGGER maintain_signal_check
BEFORE INSERT OR UPDATE ON signal_state
FOR EACH ROW EXECUTE FUNCTION maintain_signal_check();

-- Notify only when a scheduler check becomes earlier or a suspended execution
-- becomes eligible. Exact deadline extensions alone no longer affect the timer.
CREATE OR REPLACE FUNCTION wake_echo_signal_schedule()
RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    old_deadline timestamptz;
    new_deadline timestamptz;
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF OLD.pause_mode <> '' AND NEW.pause_mode = '' THEN
            PERFORM pg_notify('echo_schedule', '');
            RETURN NULL;
        END IF;
        old_deadline := CASE
            WHEN OLD.pause_mode = 'timed' THEN OLD.pause_until
            ELSE OLD.next_check_at
        END;
    END IF;

    new_deadline := CASE
        WHEN NEW.pause_mode = 'timed' THEN NEW.pause_until
        ELSE NEW.next_check_at
    END;

    IF new_deadline IS NOT NULL AND (old_deadline IS NULL OR new_deadline < old_deadline) THEN
        PERFORM pg_notify('echo_schedule', '');
    END IF;
    RETURN NULL;
END;
$$;
