-- Schedule intervals and grace periods are elapsed microseconds, not calendar intervals.
-- UTC timestamp arithmetic makes the generated expression immutable and independent of the session timezone.
ALTER TABLE signals ADD COLUMN schedule_deadline timestamptz GENERATED ALWAYS AS (
    (
        CASE
            WHEN cron <> '' THEN cron_due AT TIME ZONE 'UTC'
            ELSE (coalesce(schedule_anchor, last_ping, armed_at) AT TIME ZONE 'UTC')
                + (expected_every_ns::float8 / 1000) * interval '1 microsecond'
        END
        + (grace_period_ns::float8 / 1000) * interval '1 microsecond'
    ) AT TIME ZONE 'UTC'
) STORED;

-- Waiting, missing and paused signals have no eligible schedule deadline.
CREATE INDEX signals_schedule_deadline ON signals (schedule_deadline, id)
WHERE NOT alerting AND pause_mode = '' AND schedule_deadline IS NOT NULL;
