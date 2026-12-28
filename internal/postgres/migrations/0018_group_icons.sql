ALTER TABLE groups
    ADD COLUMN icon text NOT NULL DEFAULT '',
    ADD COLUMN icon_color text NOT NULL DEFAULT '',
    ADD COLUMN icon_content bytea,
    ADD COLUMN icon_content_type text,
    ADD CONSTRAINT group_icon_content CHECK (
        (icon = 'custom' AND icon_content IS NOT NULL AND icon_content_type IS NOT NULL
            AND icon_content_type IN ('image/svg+xml', 'image/png'))
        OR (icon <> 'custom' AND icon_content IS NULL AND icon_content_type IS NULL)
    ) NOT VALID;
