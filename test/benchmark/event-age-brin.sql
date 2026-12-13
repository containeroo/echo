-- Experimental replacement in disposable benchmark databases only.
-- Small ranges reduce false-positive heap reads; autosummarize keeps new ranges indexed.
BEGIN;
CREATE INDEX signal_events_retention_brin
ON signal_events USING brin (occurred_at)
WITH (pages_per_range = 32, autosummarize = on);
DROP INDEX signal_events_retention;
COMMIT;
