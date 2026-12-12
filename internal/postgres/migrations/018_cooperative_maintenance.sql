-- A durable request and scan cursor allow separate server and maintenance processes to cooperate.
ALTER TABLE maintenance_status
    ADD COLUMN requested boolean NOT NULL DEFAULT false,
    ADD COLUMN ping_cursor text NOT NULL DEFAULT '',
    ADD COLUMN history_floor timestamptz,
    ADD COLUMN pruned_ping_events bigint NOT NULL DEFAULT 0;
