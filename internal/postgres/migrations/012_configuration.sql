-- Stable provisioning identities are separate from browser slugs and permanent ping IDs.
ALTER TABLE groups ADD COLUMN config_key text, ADD COLUMN config_digest bytea;
ALTER TABLE signals ADD COLUMN config_key text, ADD COLUMN config_digest bytea;
ALTER TABLE receivers ADD COLUMN config_key text, ADD COLUMN config_digest bytea;
ALTER TABLE secrets ADD COLUMN config_key text, ADD COLUMN config_digest bytea;

CREATE UNIQUE INDEX groups_config_key_unique ON groups (config_key);
CREATE UNIQUE INDEX signals_config_key_unique ON signals (group_id, config_key);
CREATE UNIQUE INDEX receivers_config_key_unique ON receivers (group_id, config_key) NULLS NOT DISTINCT WHERE config_key IS NOT NULL;
CREATE UNIQUE INDEX secrets_config_key_unique ON secrets (group_id, config_key) NULLS NOT DISTINCT WHERE config_key IS NOT NULL;

ALTER TABLE groups ADD CHECK ((config_key IS NULL) = (config_digest IS NULL));
ALTER TABLE signals ADD CHECK ((config_key IS NULL) = (config_digest IS NULL));
ALTER TABLE receivers ADD CHECK ((config_key IS NULL) = (config_digest IS NULL));
ALTER TABLE secrets ADD CHECK ((config_key IS NULL) = (config_digest IS NULL));

-- The encrypted digest prevents leaking low-entropy values from configuration files.
CREATE TABLE configuration_revision (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    revision bigint NOT NULL CHECK (revision > 0),
    digest bytea NOT NULL
);
