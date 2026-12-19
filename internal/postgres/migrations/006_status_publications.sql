-- A separate random group key prevents public links from exposing internal identifiers.
ALTER TABLE groups ADD COLUMN status_key uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE;

CREATE TABLE status_publications (
    signal_id uuid PRIMARY KEY REFERENCES signals(id) ON DELETE CASCADE,
    group_id text NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    public_key uuid NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    label text NOT NULL CHECK (char_length(label) BETWEEN 1 AND 48),
    listed boolean NOT NULL
);

CREATE INDEX status_publications_group ON status_publications(group_id) WHERE listed;

-- A move crosses the authorization boundary. Moving back must not revive old links.
CREATE FUNCTION revoke_moved_publication() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM status_publications WHERE signal_id = OLD.id;
    RETURN NEW;
END;
$$;

CREATE TRIGGER revoke_moved_publication AFTER UPDATE OF group_id ON signals
    FOR EACH ROW WHEN (OLD.group_id IS DISTINCT FROM NEW.group_id)
    EXECUTE FUNCTION revoke_moved_publication();

-- Only grant the standalone reader access to these projections.
CREATE VIEW published_status WITH (security_barrier = true) AS
SELECT p.public_key, p.label,
       CASE WHEN p.listed THEN g.status_key END AS group_key,
       CASE
           WHEN st.pause_mode <> '' THEN 'paused'
           WHEN st.alerting OR st.schedule_deadline <= now() OR EXISTS (
               SELECT 1 FROM signal_runs r
               WHERE r.signal_id = p.signal_id AND r.outcome = 'running'
                 AND least(r.deadline, r.heartbeat_deadline, r.progress_deadline) <= now()
           ) THEN 'missing'
           WHEN st.schedule_deadline IS NULL THEN 'waiting'
           ELSE 'active'
       END AS state
FROM status_publications p
JOIN groups g ON g.id = p.group_id
JOIN signal_state st ON st.id = p.signal_id;

-- Clip outages to retained, unpaused coverage. Keep this off the status-only path.
CREATE VIEW published_availability WITH (security_barrier = true) AS
SELECT p.public_key,
       100.0 * (1 - measured.down / nullif(measured.covered, 0)) AS percentage
FROM status_publications p
JOIN signal_state st ON st.id = p.signal_id
CROSS JOIN LATERAL (
    SELECT greatest(st.history_since, now() - interval '720 hours',
                    (SELECT history_floor FROM maintenance_status WHERE singleton)) AS since,
           CASE
               WHEN st.pause_mode <> '' THEN NULL
               WHEN st.alerting THEN st.missing_since
               ELSE least(st.schedule_deadline, (
                   SELECT min(least(r.deadline, r.heartbeat_deadline, r.progress_deadline))
                   FROM signal_runs r WHERE r.signal_id = p.signal_id AND r.outcome = 'running'
               ))
           END AS outage
) bounds
CROSS JOIN LATERAL (
    SELECT tstzmultirange(tstzrange(least(bounds.since, now()), now(), '[)')) - coalesce((
        SELECT range_agg(tstzrange(a.started_at, a.ended_at, '[)'))
        FROM signal_pauses a WHERE a.signal_id = p.signal_id
    ), '{}'::tstzmultirange) AS coverage,
    coalesce((
        SELECT range_agg(tstzrange(e.outage_start, e.occurred_at, '[)'))
        FROM signal_events e
        WHERE e.signal_id = p.signal_id AND e.kind IN ('restored', 'paused')
          AND e.occurred_at > bounds.since AND e.occurred_at > e.outage_start
    ), '{}'::tstzmultirange) + CASE WHEN bounds.outage < now()
        THEN tstzmultirange(tstzrange(bounds.outage, now(), '[)'))
        ELSE '{}'::tstzmultirange END AS outages
) spans
CROSS JOIN LATERAL (
    SELECT (SELECT sum(extract(epoch FROM upper(s) - lower(s))) FROM unnest(spans.coverage) s) AS covered,
           coalesce((SELECT sum(extract(epoch FROM upper(s) - lower(s)))
                     FROM unnest(spans.coverage * spans.outages) s), 0) AS down
) measured
WHERE st.history_since IS NOT NULL;
