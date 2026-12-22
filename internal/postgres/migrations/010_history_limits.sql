-- Resume each count sweep independently after the maintenance budget expires.
CREATE TABLE history_cursors (
    category text PRIMARY KEY,
    last_signal uuid
);

-- Exclude ordinary pings from the transition index on the ingestion path.
CREATE INDEX signal_events_transitions ON signal_events (signal_id, occurred_at DESC, id DESC)
WHERE kind <> 'ping';
CREATE INDEX signal_pauses_closed ON signal_pauses (signal_id, ended_at DESC, id DESC)
WHERE ended_at IS NOT NULL;

-- Avoid joining every ping to find a signal's newest terminal notifications.
ALTER TABLE notification_deliveries ADD COLUMN signal_id uuid;
UPDATE notification_deliveries n SET signal_id = e.signal_id
FROM signal_events e WHERE e.id = n.event_id;
ALTER TABLE notification_deliveries ALTER COLUMN signal_id SET NOT NULL;

CREATE FUNCTION set_notification_signal() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    SELECT signal_id INTO NEW.signal_id FROM signal_events WHERE id = NEW.event_id;
    RETURN NEW;
END;
$$;

CREATE TRIGGER notification_signal
BEFORE INSERT OR UPDATE OF event_id ON notification_deliveries
FOR EACH ROW EXECUTE FUNCTION set_notification_signal();

CREATE INDEX notification_deliveries_finished
ON notification_deliveries (signal_id, finished_at DESC, id DESC)
WHERE finished_at IS NOT NULL;
