-- Preserve the externally visible canonical spelling; reject unexpected legacy IDs.
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM signals
        WHERE length(id) <> 36 OR id !~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
    ) THEN
        RAISE EXCEPTION 'native signal UUID migration requires canonical lowercase UUID identifiers';
    END IF;
END;
$$;

-- All references must change together, including the deferred reverse state FK.
ALTER TABLE signals DROP CONSTRAINT signals_state_required;
ALTER TABLE signal_state DROP CONSTRAINT signal_state_id_fkey;
ALTER TABLE signal_events DROP CONSTRAINT signal_events_signal_id_fkey;
ALTER TABLE signal_receivers DROP CONSTRAINT signal_receivers_signal_id_fkey;
ALTER TABLE signal_runs DROP CONSTRAINT signal_runs_signal_id_fkey;
ALTER TABLE signal_pauses DROP CONSTRAINT signal_pauses_signal_id_fkey;

ALTER TABLE signals ALTER COLUMN id DROP DEFAULT;
ALTER TABLE signals ALTER COLUMN id TYPE uuid USING id::uuid;
ALTER TABLE signals ALTER COLUMN id SET DEFAULT gen_random_uuid();
ALTER TABLE signal_state ALTER COLUMN id TYPE uuid USING id::uuid;
ALTER TABLE signal_events ALTER COLUMN signal_id TYPE uuid USING signal_id::uuid;
ALTER TABLE signal_receivers ALTER COLUMN signal_id TYPE uuid USING signal_id::uuid;
ALTER TABLE signal_runs ALTER COLUMN signal_id TYPE uuid USING signal_id::uuid;
ALTER TABLE signal_pauses ALTER COLUMN signal_id TYPE uuid USING signal_id::uuid;

ALTER TABLE signal_state ADD CONSTRAINT signal_state_id_fkey
    FOREIGN KEY (id) REFERENCES signals (id) ON DELETE CASCADE;
ALTER TABLE signal_events ADD CONSTRAINT signal_events_signal_id_fkey
    FOREIGN KEY (signal_id) REFERENCES signals (id) ON DELETE CASCADE;
ALTER TABLE signal_receivers ADD CONSTRAINT signal_receivers_signal_id_fkey
    FOREIGN KEY (signal_id) REFERENCES signals (id) ON DELETE CASCADE;
ALTER TABLE signal_runs ADD CONSTRAINT signal_runs_signal_id_fkey
    FOREIGN KEY (signal_id) REFERENCES signals (id) ON DELETE CASCADE;
ALTER TABLE signal_pauses ADD CONSTRAINT signal_pauses_signal_id_fkey
    FOREIGN KEY (signal_id) REFERENCES signals (id) ON DELETE CASCADE;
ALTER TABLE signals ADD CONSTRAINT signals_state_required
    FOREIGN KEY (id) REFERENCES signal_state (id) DEFERRABLE INITIALLY DEFERRED;

-- Restart the bounded retention scan after the index ordering changes. No history is removed.
UPDATE maintenance_status SET ping_cursor = '' WHERE singleton;
