-- NULL lets the first revision-aware maintenance process adopt the existing limit.
ALTER TABLE maintenance_status ADD COLUMN ping_revision integer CHECK (ping_revision >= 0);

-- A pre-revision binary can still restart during the first rolling upgrade.
CREATE FUNCTION check_ping_revision() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.ping_revision IS NULL OR NEW.ping_revision <= OLD.ping_revision THEN
        RAISE EXCEPTION 'Changing ping history capacity requires a higher ping history revision';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER check_ping_revision
BEFORE UPDATE OF ping_capacity ON maintenance_status
FOR EACH ROW WHEN (OLD.ping_revision IS NOT NULL AND NEW.ping_capacity <> OLD.ping_capacity)
EXECUTE FUNCTION check_ping_revision();
