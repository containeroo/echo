WITH owner AS (
    INSERT INTO groups (name, slug) VALUES ('Benchmark outage', 'benchmark-outage') RETURNING id
)
INSERT INTO signals (group_id, title, slug, expected_every_ns, grace_period_ns)
SELECT owner.id, 'Outage ' || n, 'outage-' || n, 86400000000000, 3600000000000
FROM owner CROSS JOIN generate_series(1, :signals::integer) AS n;
ANALYZE signals; ANALYZE signal_state;
