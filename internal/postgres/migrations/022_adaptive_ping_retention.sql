-- Count retention has its own durable schedule, independent of age-based housekeeping.
ALTER TABLE maintenance_status
    ADD COLUMN next_ping_run timestamptz,
    ADD COLUMN ping_delay_seconds integer NOT NULL DEFAULT 60
        CHECK (ping_delay_seconds BETWEEN 1 AND 60);
