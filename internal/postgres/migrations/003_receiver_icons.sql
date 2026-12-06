ALTER TABLE receivers
    ADD COLUMN icon_content bytea,
    ADD COLUMN icon_content_type text,
    ADD CONSTRAINT receiver_icon_content CHECK (
        (icon <> 'custom' AND icon_content IS NULL AND icon_content_type IS NULL)
        OR (icon = 'custom' AND icon_content IS NOT NULL
            AND icon_content_type IS NOT NULL
            AND icon_content_type IN ('image/svg+xml', 'image/png')
            AND octet_length(icon_content) BETWEEN 1 AND 262144)
    );
