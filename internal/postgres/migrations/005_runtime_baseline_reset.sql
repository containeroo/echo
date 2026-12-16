-- A reset excludes every execution that already existed, including running ones.
-- Run identities are assigned under the signal lock; their sequence uses CACHE 1.
ALTER TABLE signals ADD COLUMN runtime_baseline_reset_after bigint NOT NULL DEFAULT 0
    CHECK (runtime_baseline_reset_after >= 0);

ALTER TABLE signal_events DROP CONSTRAINT signal_events_kind_check;
ALTER TABLE signal_events ADD CONSTRAINT signal_events_kind_check CHECK (kind IN (
    'ping', 'missing', 'restored', 'started', 'failure', 'paused', 'resumed', 'runtime_warning',
    'runtime_degraded', 'runtime_recovered', 'runtime_baseline_reset'
));
