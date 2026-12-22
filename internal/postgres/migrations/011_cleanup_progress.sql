-- Save unfinished sweeps across leader changes and independent schedule runs.
ALTER TABLE maintenance_status
    ADD COLUMN pending_general integer NOT NULL DEFAULT 0,
    ADD COLUMN pending_pings boolean NOT NULL DEFAULT false;
