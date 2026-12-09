-- An explicit start advances the scheduling baseline independently of successful completion.
ALTER TABLE signals ADD COLUMN schedule_anchor timestamptz;
ALTER TABLE signals ADD COLUMN last_failure_at timestamptz;
ALTER TABLE signals ADD COLUMN failure_reason text NOT NULL DEFAULT '';
UPDATE signals s SET last_failure_at = missing_since,
    failure_reason = coalesce((SELECT reason FROM signal_events e
        WHERE e.signal_id = s.id AND e.kind IN ('failure', 'missing')
        ORDER BY occurred_at DESC, id DESC LIMIT 1), 'Signal missing')
WHERE alerting;
ALTER TABLE signals ADD COLUMN max_runtime_ns bigint NOT NULL DEFAULT 0 CHECK (max_runtime_ns >= 0);

CREATE TABLE signal_runs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    signal_id text NOT NULL REFERENCES signals ON DELETE CASCADE,
    run_id uuid,
    started_at timestamptz,
    finished_at timestamptz,
    deadline timestamptz,
    exit_code integer CHECK (exit_code BETWEEN 0 AND 255),
    outcome text NOT NULL CHECK (outcome IN ('running', 'success', 'failed', 'timed_out')),
    UNIQUE (signal_id, run_id),
    CHECK ((finished_at IS NULL) = (outcome = 'running')),
    CHECK (started_at IS NOT NULL OR finished_at IS NOT NULL),
    CHECK (finished_at IS NULL OR started_at IS NULL OR finished_at >= started_at),
    CHECK (deadline IS NULL OR started_at IS NOT NULL),
    CHECK (outcome <> 'timed_out' OR deadline IS NOT NULL)
);
-- Only one unkeyed execution can be correlated at a time. Explicit IDs permit overlap.
CREATE UNIQUE INDEX signal_runs_implicit_running ON signal_runs (signal_id)
WHERE run_id IS NULL AND outcome = 'running';
CREATE INDEX signal_runs_deadline ON signal_runs (deadline, signal_id)
WHERE outcome = 'running' AND deadline IS NOT NULL;
CREATE INDEX signal_runs_finished ON signal_runs (signal_id, finished_at DESC, id DESC)
WHERE finished_at IS NOT NULL;
CREATE INDEX signal_runs_implicit_latest ON signal_runs (signal_id, id DESC)
WHERE run_id IS NULL;
CREATE INDEX signal_runs_active ON signal_runs (signal_id, started_at)
WHERE outcome = 'running';
CREATE INDEX signal_runs_retention ON signal_runs (finished_at)
WHERE finished_at IS NOT NULL;

CREATE TRIGGER run_schedule_changed
AFTER INSERT OR UPDATE OR DELETE ON signal_runs
FOR EACH ROW EXECUTE FUNCTION wake_echo_worker('echo_schedule');

-- Describe the initial monitoring event accurately when a start arms a waiting signal.
CREATE OR REPLACE FUNCTION record_monitoring_start()
RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.history_since IS NULL THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'UPDATE' THEN
        IF OLD.history_since IS NOT NULL THEN
            RETURN NULL;
        END IF;
    END IF;
    INSERT INTO signal_events (signal_id, kind, occurred_at, reason)
    VALUES (NEW.id, 'started', NEW.history_since,
        CASE WHEN NEW.alerting THEN 'First failure'
             WHEN NEW.last_ping IS NOT NULL THEN 'First ping'
             WHEN NEW.schedule_anchor IS NOT NULL THEN 'First execution start'
             ELSE 'Start immediately' END);
    RETURN NULL;
END;
$$;
