-- Offline, optional conversion for Echo schemas 005, 006, 014 and 015. Run as the schema owner.
BEGIN;
SET LOCAL lock_timeout = '5s';
LOCK TABLE signal_events, deliveries, notification_deliveries IN ACCESS EXCLUSIVE MODE;

DO $$
BEGIN
    IF coalesce((SELECT max(version) FROM echo_schema_migrations), 0) NOT IN (5, 6, 14, 15) OR
       (SELECT relkind FROM pg_class WHERE oid = 'signal_events'::regclass) <> 'r' THEN
        RAISE EXCEPTION 'Expected an unpartitioned Echo schema at version 005, 006, 014 or 015';
    END IF;
END
$$;

-- ID remains globally unique and both delivery tables keep their single-column references.
CREATE TABLE partitioned_events (LIKE signal_events INCLUDING ALL) PARTITION BY HASH (id);
DO $$
BEGIN
    FOR i IN 0..3 LOOP
        EXECUTE format('CREATE TABLE signal_events_p%s PARTITION OF partitioned_events
                        FOR VALUES WITH (MODULUS 4, REMAINDER %s)', i, i);
    END LOOP;
END
$$;

INSERT INTO partitioned_events OVERRIDING SYSTEM VALUE SELECT * FROM signal_events;
SELECT setval(pg_get_serial_sequence('partitioned_events', 'id'),
              greatest((SELECT max(id) FROM partitioned_events),
                       (SELECT last_value FROM signal_events_id_seq)), true);

ALTER TABLE partitioned_events ADD CONSTRAINT signal_events_signal_id_fkey
    FOREIGN KEY (signal_id) REFERENCES signals(id) ON DELETE CASCADE;
ALTER TABLE deliveries DROP CONSTRAINT deliveries_event_id_fkey;
ALTER TABLE notification_deliveries DROP CONSTRAINT notification_deliveries_event_id_fkey;
-- Capture the definition before renaming so it resolves to the new table.
-- Replacing the view in place preserves its owner and reader grants.
DO $$
DECLARE
    availability_sql text;
    activity_sql text;
BEGIN
    IF (SELECT max(version) FROM echo_schema_migrations) >= 6 THEN
        availability_sql := pg_get_viewdef('published_availability'::regclass);
    END IF;

    IF (SELECT max(version) FROM echo_schema_migrations) >= 14 THEN
        activity_sql := pg_get_viewdef('signal_activity'::regclass);
    END IF;

    ALTER TABLE signal_events RENAME TO unpartitioned_events;
    ALTER TABLE partitioned_events RENAME TO signal_events;

    IF activity_sql IS NOT NULL THEN
        EXECUTE 'CREATE OR REPLACE VIEW signal_activity AS ' || activity_sql;
    END IF;
    IF availability_sql IS NOT NULL THEN
        EXECUTE 'CREATE OR REPLACE VIEW published_availability WITH (security_barrier = true) AS ' || availability_sql;
    END IF;
END
$$;

DROP TABLE unpartitioned_events;
ALTER SEQUENCE partitioned_events_id_seq RENAME TO signal_events_id_seq;
ALTER TABLE deliveries ADD CONSTRAINT deliveries_event_id_fkey
    FOREIGN KEY (event_id) REFERENCES signal_events(id) ON DELETE CASCADE;
ALTER TABLE notification_deliveries ADD CONSTRAINT notification_deliveries_event_id_fkey
    FOREIGN KEY (event_id) REFERENCES signal_events(id) ON DELETE CASCADE;
ANALYZE signal_events;
COMMIT;
