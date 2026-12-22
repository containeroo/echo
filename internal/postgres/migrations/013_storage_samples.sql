-- The maintenance leader keeps a short database size history for administrators.
CREATE TABLE storage_samples (
    sampled_at timestamptz PRIMARY KEY,
    bytes bigint NOT NULL
);

ALTER TABLE maintenance_status ADD COLUMN last_successful_cleanup timestamptz;
