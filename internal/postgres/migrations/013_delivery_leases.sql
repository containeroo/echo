-- A claim survives process failure without holding a transaction during network I/O.
ALTER TABLE deliveries
    ADD COLUMN lease_token uuid,
    ADD COLUMN lease_expires_at timestamptz,
    ADD CHECK ((lease_token IS NULL) = (lease_expires_at IS NULL));

-- Find older events for the same receiver without scanning unrelated queue entries.
CREATE INDEX deliveries_receiver_event ON deliveries (receiver_id, event_id);

-- A failed attempt can expose a retry deadline earlier than the former lease expiration.
CREATE TRIGGER delivery_rescheduled
AFTER UPDATE OF next_attempt ON deliveries
FOR EACH ROW EXECUTE FUNCTION wake_echo_worker('echo_delivery');
