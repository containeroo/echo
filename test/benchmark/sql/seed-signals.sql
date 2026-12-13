BEGIN;
WITH owner AS (
    INSERT INTO groups (name, slug) VALUES ('Benchmark', 'benchmark') RETURNING id
), seeded AS (
    INSERT INTO signals (group_id, title, slug, expected_every_ns, grace_period_ns)
    SELECT owner.id, 'Benchmark ' || n, 'benchmark-' || n, 86400000000000, 3600000000000
    FROM owner CROSS JOIN generate_series(1, :signals::integer) AS n
    RETURNING id
)
SELECT id FROM seeded;
UPDATE signal_state SET last_ping = now()
WHERE id IN (SELECT s.id FROM signals s JOIN groups g ON g.id = s.group_id WHERE g.slug = 'benchmark');
COMMIT;
