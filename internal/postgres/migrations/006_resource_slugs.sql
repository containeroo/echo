-- Assign stable browser identifiers without modifying existing ping aliases.
ALTER TABLE signals ADD COLUMN slug text;
ALTER TABLE receivers ADD COLUMN slug text;

CREATE UNIQUE INDEX signals_group_slug_unique ON signals (group_id, slug);
CREATE UNIQUE INDEX receivers_group_slug_unique ON receivers (group_id, slug) WHERE group_id IS NOT NULL;
CREATE UNIQUE INDEX receivers_global_slug_unique ON receivers (slug) WHERE group_id IS NULL;

DO $$
DECLARE
    entry record;
    base text;
    candidate text;
    suffix text;
    number integer;
BEGIN
    FOR entry IN SELECT id, group_id, title AS name FROM signals ORDER BY id LOOP
        base := trim(BOTH '-' FROM left(trim(BOTH '-' FROM lower(regexp_replace(entry.name COLLATE "C", '[^A-Za-z0-9]+', '-', 'g'))), 32));
        IF base = '' THEN
            base := 'signal';
        END IF;
        candidate := base;
        number := 1;
        WHILE candidate IN ('new', 'configure', 'preview', 'move', 'delete') OR EXISTS (
            SELECT 1 FROM signals WHERE group_id = entry.group_id AND slug = candidate
        ) LOOP
            number := number + 1;
            suffix := '-' || number::text;
            candidate := rtrim(left(base, 32 - length(suffix)), '-') || suffix;
        END LOOP;
        UPDATE signals SET slug = candidate WHERE id = entry.id;
    END LOOP;
    FOR entry IN SELECT id, group_id, name FROM receivers ORDER BY id LOOP
        base := trim(BOTH '-' FROM left(trim(BOTH '-' FROM lower(regexp_replace(entry.name COLLATE "C", '[^A-Za-z0-9]+', '-', 'g'))), 32));
        IF base = '' THEN
            base := 'receiver';
        END IF;
        candidate := base;
        number := 1;
        WHILE candidate IN ('new', 'configure', 'preview', 'move', 'delete') OR EXISTS (
            SELECT 1 FROM receivers WHERE group_id IS NOT DISTINCT FROM entry.group_id AND slug = candidate
        ) LOOP
            number := number + 1;
            suffix := '-' || number::text;
            candidate := rtrim(left(base, 32 - length(suffix)), '-') || suffix;
        END LOOP;
        UPDATE receivers SET slug = candidate WHERE id = entry.id;
    END LOOP;
END;
$$;

ALTER TABLE signals ALTER COLUMN slug SET NOT NULL;
ALTER TABLE receivers ALTER COLUMN slug SET NOT NULL;
ALTER TABLE signals ADD CONSTRAINT signals_slug_format CHECK (
    length(slug) BETWEEN 1 AND 32 AND slug COLLATE "C" ~ '^[a-z0-9]([a-z0-9-]*[a-z0-9])?$'
    AND slug NOT IN ('new', 'configure', 'preview', 'move', 'delete')
);
ALTER TABLE receivers ADD CONSTRAINT receivers_slug_format CHECK (
    length(slug) BETWEEN 1 AND 32 AND slug COLLATE "C" ~ '^[a-z0-9]([a-z0-9-]*[a-z0-9])?$'
    AND slug NOT IN ('new', 'configure', 'preview', 'move', 'delete')
);
