-- Failure bodies are opt-in and stored only with the failed execution and its events.
ALTER TABLE signals ADD COLUMN failure_messages boolean NOT NULL DEFAULT false;
ALTER TABLE signal_runs ADD COLUMN failure_message text NOT NULL DEFAULT ''
    CHECK (octet_length(failure_message) <= 2048 AND (failure_message = '' OR outcome = 'failed'));
ALTER TABLE signal_events ADD COLUMN failure_message text NOT NULL DEFAULT ''
    CHECK (octet_length(failure_message) <= 2048 AND (failure_message = '' OR kind IN ('failure', 'missing')));
