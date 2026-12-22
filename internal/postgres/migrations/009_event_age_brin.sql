-- Age pruning discovers expired ID bounds once, then walks the primary key.
CREATE INDEX signal_events_retention_brin ON signal_events USING brin (occurred_at)
WITH (pages_per_range = 32, autosummarize = on);
DROP INDEX signal_events_retention;
