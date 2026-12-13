-- Locate an active receiver lease without scanning unrelated delivery rows.
CREATE INDEX deliveries_receiver_lease ON deliveries (receiver_id, lease_expires_at)
WHERE lease_expires_at IS NOT NULL;
