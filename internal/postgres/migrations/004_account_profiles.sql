ALTER TABLE local_users
    ADD COLUMN email text NOT NULL DEFAULT '',
    ADD COLUMN display_name text NOT NULL DEFAULT '',
    ADD COLUMN display_name_override text NOT NULL DEFAULT '';
