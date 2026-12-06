-- Muting is local to an assignment; existing assignments remain enabled.
ALTER TABLE signal_receivers ADD COLUMN enabled boolean NOT NULL DEFAULT true;

-- Preserve notification history when pending work is cancelled by a mute or removal.
CREATE OR REPLACE FUNCTION record_notification_cancellation()
RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    UPDATE notification_deliveries
    SET status = 'cancelled', finished_at = clock_timestamp(), updated_at = clock_timestamp(),
        last_error = 'Receiver muted, removed or no longer in scope'
    WHERE event_id = OLD.event_id AND receiver_id = OLD.receiver_id
      AND status IN ('pending', 'retrying');
    RETURN NULL;
END;
$$;

-- Queue removal can expose an earlier deadline for another signal using the same receiver.
CREATE TRIGGER delivery_removed
AFTER DELETE ON deliveries
FOR EACH ROW EXECUTE FUNCTION wake_echo_worker('echo_delivery');
