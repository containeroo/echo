-- Keep configuration and detector state out of the ordinary ping hot row.
ALTER TABLE signals
    ADD COLUMN degradation_percent integer NOT NULL DEFAULT 0 CHECK (degradation_percent BETWEEN 0 AND 10000),
    ADD COLUMN degradation_minimum_ns bigint NOT NULL DEFAULT 0 CHECK (degradation_minimum_ns >= 0),
    ADD COLUMN degradation_consecutive integer NOT NULL DEFAULT 0 CHECK (degradation_consecutive BETWEEN 0 AND 30);

CREATE TABLE signal_degradation (
    signal_id uuid PRIMARY KEY REFERENCES signals(id) ON DELETE CASCADE,
    streak integer NOT NULL CHECK (streak BETWEEN 1 AND 30),
    active boolean NOT NULL,
    reference_baseline_ns bigint NOT NULL CHECK (reference_baseline_ns >= 0)
);

-- Preserve the comparison used at completion time, even when older runs are pruned.
ALTER TABLE signal_runs
    ADD COLUMN runtime_baseline_ns bigint CHECK (runtime_baseline_ns >= 0),
    ADD COLUMN runtime_anomaly boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT signal_runs_runtime_baseline_check CHECK (
        (runtime_baseline_ns IS NULL OR (outcome = 'success' AND started_at IS NOT NULL))
        AND (NOT runtime_anomaly OR runtime_baseline_ns IS NOT NULL)
    );

CREATE INDEX signal_runs_successful_runtime ON signal_runs (signal_id, finished_at DESC, id DESC)
    WHERE outcome = 'success' AND started_at IS NOT NULL AND finished_at IS NOT NULL;

ALTER TABLE signal_events DROP CONSTRAINT signal_events_kind_check;
ALTER TABLE signal_events ADD CONSTRAINT signal_events_kind_check CHECK (kind IN (
    'ping', 'missing', 'restored', 'started', 'failure', 'paused', 'resumed', 'runtime_warning',
    'runtime_degraded', 'runtime_recovered'
));

-- Reconfiguring detection clears the previous streak without inventing a recovery event.
CREATE FUNCTION reset_signal_degradation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM signal_degradation WHERE signal_id = NEW.id;
    RETURN NEW;
END;
$$;

CREATE TRIGGER signals_reset_degradation
AFTER UPDATE OF degradation_percent, degradation_minimum_ns, degradation_consecutive ON signals
FOR EACH ROW WHEN (
    OLD.degradation_percent IS DISTINCT FROM NEW.degradation_percent OR
    OLD.degradation_minimum_ns IS DISTINCT FROM NEW.degradation_minimum_ns OR
    OLD.degradation_consecutive IS DISTINCT FROM NEW.degradation_consecutive
)
EXECUTE FUNCTION reset_signal_degradation();
