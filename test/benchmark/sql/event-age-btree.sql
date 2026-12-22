-- Restore the pre-009 index only in the disposable comparison database.
BEGIN;
CREATE INDEX signal_events_retention ON signal_events (occurred_at);
DROP INDEX signal_events_retention_brin;
COMMIT;
