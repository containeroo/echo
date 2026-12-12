-- Current delivery processing relies on the schedule captured when the event was recorded.
-- Reject obsolete development databases instead of silently reconstructing notification context.
DO $$
BEGIN
    IF EXISTS (
        SELECT 1
        FROM signal_events e
        WHERE e.kind IN ('missing', 'restored', 'runtime_warning')
          AND (e.schedule_every_ns IS NULL OR e.schedule_grace_ns IS NULL
            OR e.schedule_cron IS NULL OR e.schedule_timezone IS NULL)
          AND (EXISTS (SELECT 1 FROM deliveries d WHERE d.event_id = e.id)
            OR EXISTS (SELECT 1 FROM notification_deliveries n WHERE n.event_id = e.id AND n.status = 'exhausted'))
    ) THEN
        RAISE EXCEPTION 'obsolete notification snapshots exist; recreate the development database before starting this version';
    END IF;
END $$;
