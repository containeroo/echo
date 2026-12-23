ALTER TABLE signals ADD COLUMN metrics jsonb NOT NULL DEFAULT '[]'
    CHECK (jsonb_typeof(metrics) = 'array' AND jsonb_array_length(metrics) <= 10);

ALTER TABLE signal_events DROP CONSTRAINT signal_events_kind_check;
ALTER TABLE signal_events ADD CONSTRAINT signal_events_kind_check CHECK (kind IN (
    'ping', 'missing', 'restored', 'started', 'failure', 'paused', 'resumed', 'runtime_warning',
    'runtime_degraded', 'runtime_recovered', 'runtime_baseline_reset', 'metric_failed', 'metric_recovered'
));

CREATE TABLE signal_metric_state (
    signal_id uuid NOT NULL REFERENCES signals(id) ON DELETE CASCADE,
    name text NOT NULL,
    sequence bigint NOT NULL CHECK (sequence > 0),
    streaks integer[] NOT NULL,
    PRIMARY KEY (signal_id, name)
);

-- Each slot retains its last cycle until the next cycle replaces it.
CREATE TABLE signal_metric_history (
    signal_id uuid NOT NULL,
    name text NOT NULL,
    slot integer NOT NULL CHECK (slot >= 0),
    sequence bigint NOT NULL,
    timestamps timestamptz[] NOT NULL CHECK (cardinality(timestamps) BETWEEN 1 AND 16),
    samples double precision[] NOT NULL CHECK (cardinality(samples) = cardinality(timestamps)),
    PRIMARY KEY (signal_id, name, slot),
    FOREIGN KEY (signal_id, name) REFERENCES signal_metric_state ON DELETE CASCADE
);

-- Streak positions are meaningful only for the exact list of conditions.
CREATE FUNCTION reconcile_signal_metrics() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM signal_metric_state s
    WHERE s.signal_id = NEW.id AND NOT EXISTS (
        SELECT FROM jsonb_array_elements(NEW.metrics) m
        WHERE m->>'name' = s.name
    );

    UPDATE signal_metric_state s SET streaks = '{}'
    FROM jsonb_array_elements(NEW.metrics) n
    JOIN jsonb_array_elements(OLD.metrics) o ON n->>'name' = o->>'name'
    WHERE s.signal_id = NEW.id AND s.name = n->>'name'
      AND n->'conditions' IS DISTINCT FROM o->'conditions';
    RETURN NEW;
END;
$$;

CREATE TRIGGER reconcile_signal_metrics AFTER UPDATE OF metrics ON signals
FOR EACH ROW WHEN (OLD.metrics IS DISTINCT FROM NEW.metrics)
EXECUTE FUNCTION reconcile_signal_metrics();
