ALTER TABLE maintenance_status
    ADD COLUMN metric_capacity integer NOT NULL DEFAULT 1000,
    ADD COLUMN availability_window interval NOT NULL DEFAULT interval '720 hours',
    ADD COLUMN reconcile_after timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN reconcile_cursor uuid,
    ADD COLUMN last_reconciliation timestamptz,
    ADD COLUMN sample_after timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN session_after timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN history_limits integer[];

CREATE TABLE history_queue (
    category text NOT NULL,
    signal_id uuid NOT NULL REFERENCES signals(id) ON DELETE CASCADE,
    queued_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    PRIMARY KEY (category, signal_id)
);
CREATE INDEX history_queue_order ON history_queue(category, queued_at, signal_id);

-- Lock an existing request so a concurrent worker cannot acknowledge unseen writes.
CREATE FUNCTION enqueue_history() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    category_name text := TG_ARGV[0];
BEGIN
    IF TG_TABLE_NAME = 'signal_events' THEN
        IF NEW.kind = 'ping' THEN
            category_name := 'pings';
        END IF;
    END IF;
    INSERT INTO history_queue(category, signal_id) VALUES (category_name, NEW.signal_id)
    ON CONFLICT (category, signal_id) DO UPDATE SET queued_at = excluded.queued_at WHERE false;
    RETURN NULL;
END;
$$;

CREATE TRIGGER queue_events AFTER INSERT ON signal_events
    FOR EACH ROW EXECUTE FUNCTION enqueue_history('events');
CREATE TRIGGER queue_runs AFTER INSERT OR UPDATE OF finished_at ON signal_runs
    FOR EACH ROW WHEN (NEW.finished_at IS NOT NULL) EXECUTE FUNCTION enqueue_history('runs');
CREATE TRIGGER queue_notifications AFTER INSERT OR UPDATE OF finished_at ON notification_deliveries
    FOR EACH ROW WHEN (NEW.finished_at IS NOT NULL) EXECUTE FUNCTION enqueue_history('deliveries');
CREATE TRIGGER queue_pauses AFTER INSERT OR UPDATE OF ended_at ON signal_pauses
    FOR EACH ROW WHEN (NEW.ended_at IS NOT NULL) EXECUTE FUNCTION enqueue_history('pauses');

-- Keep only the timestamps needed to clip partial days after detail pruning.
CREATE TABLE availability_archive (
    signal_id uuid NOT NULL REFERENCES signals(id) ON DELETE CASCADE,
    kind text NOT NULL,
    started_at timestamptz,
    ended_at timestamptz NOT NULL
);
CREATE INDEX availability_archive_signal ON availability_archive(signal_id, ended_at);
CREATE INDEX availability_archive_expiry ON availability_archive(ended_at);

CREATE VIEW availability_events AS
    SELECT signal_id, kind, outage_start, occurred_at FROM signal_events
    WHERE kind IN ('missing', 'restored', 'paused')
    UNION ALL
    SELECT signal_id, kind, started_at, ended_at FROM availability_archive WHERE kind <> 'pause';

CREATE VIEW availability_pauses AS
    SELECT signal_id, started_at, ended_at FROM signal_pauses
    UNION ALL
    SELECT signal_id, started_at, ended_at FROM availability_archive WHERE kind = 'pause';

CREATE TABLE activity_boundaries (
    signal_id uuid PRIMARY KEY REFERENCES signals(id) ON DELETE CASCADE,
    since timestamptz NOT NULL
);

-- Preserve the existing security barrier and grants on the public projection.
CREATE OR REPLACE VIEW published_availability WITH (security_barrier = true) AS
SELECT p.public_key,
       100.0 * (1 - measured.down / nullif(measured.covered, 0)) AS percentage,
       extract(epoch FROM m.availability_window)::bigint AS window_seconds
FROM status_publications p
JOIN signal_state st ON st.id = p.signal_id
JOIN maintenance_status m ON m.singleton
CROSS JOIN LATERAL (
    SELECT greatest(st.history_since, now() - m.availability_window, m.history_floor) AS since,
           CASE
               WHEN st.pause_mode <> '' THEN NULL
               WHEN st.alerting THEN st.missing_since
               ELSE least(st.schedule_deadline, (
                   SELECT min(least(r.deadline, r.heartbeat_deadline, r.progress_deadline))
                   FROM signal_runs r
                   WHERE r.signal_id = p.signal_id AND r.outcome = 'running'
               ))
           END AS outage
) bounds
CROSS JOIN LATERAL (
    SELECT tstzmultirange(tstzrange(least(bounds.since, now()), now(), '[)')) - coalesce((
               SELECT range_agg(tstzrange(a.started_at, a.ended_at, '[)'))
               FROM availability_pauses a
               WHERE a.signal_id = p.signal_id AND (a.ended_at IS NULL OR a.ended_at > bounds.since)
           ), '{}'::tstzmultirange) AS coverage,
           coalesce((
               SELECT range_agg(tstzrange(e.outage_start, e.occurred_at, '[)'))
               FROM availability_events e
               WHERE e.signal_id = p.signal_id AND e.kind IN ('restored', 'paused')
                 AND e.occurred_at > bounds.since AND e.occurred_at > e.outage_start
           ), '{}'::tstzmultirange) +
           CASE WHEN bounds.outage < now()
                THEN tstzmultirange(tstzrange(bounds.outage, now(), '[)'))
                ELSE '{}'::tstzmultirange END AS outages
) spans
CROSS JOIN LATERAL (
    SELECT (SELECT sum(extract(epoch FROM upper(s) - lower(s))) FROM unnest(spans.coverage) s) AS covered,
           coalesce((SELECT sum(extract(epoch FROM upper(s) - lower(s)))
                     FROM unnest(spans.coverage * spans.outages) s), 0) AS down
) measured
WHERE st.history_since IS NOT NULL;
