-- Revision protection is opt-in for each managed resource, not the entire directory.
ALTER TABLE groups ADD COLUMN config_revision bigint CHECK (config_revision IS NULL OR (config_revision > 0 AND config_key IS NOT NULL));
ALTER TABLE secrets ADD COLUMN config_revision bigint CHECK (config_revision IS NULL OR (config_revision > 0 AND config_key IS NOT NULL));
ALTER TABLE receivers ADD COLUMN config_revision bigint CHECK (config_revision IS NULL OR (config_revision > 0 AND config_key IS NOT NULL));
ALTER TABLE signals ADD COLUMN config_revision bigint CHECK (config_revision IS NULL OR (config_revision > 0 AND config_key IS NOT NULL));

DROP TABLE configuration_revision;
