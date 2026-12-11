-- Successful summaries are independently opt-in and never modify existing failure diagnostics.
ALTER TABLE signals ADD COLUMN success_summaries boolean NOT NULL DEFAULT false;
ALTER TABLE signal_runs ADD COLUMN execution_summary text NOT NULL DEFAULT ''
    CHECK (octet_length(execution_summary) <= 2048 AND (execution_summary = '' OR outcome = 'success'));
ALTER TABLE signal_events ADD COLUMN execution_summary text NOT NULL DEFAULT ''
    CHECK (octet_length(execution_summary) <= 2048 AND (execution_summary = '' OR kind IN ('ping', 'restored')));
