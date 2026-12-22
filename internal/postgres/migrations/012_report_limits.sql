-- Each active limit retains at most one counter per resource across all replicas.
CREATE TABLE signal_report_limits (
    id uuid PRIMARY KEY REFERENCES signals(id) ON DELETE CASCADE,
    started_at timestamptz NOT NULL,
    used integer NOT NULL
);
CREATE TABLE group_report_limits (
    id text PRIMARY KEY REFERENCES groups(id) ON DELETE CASCADE,
    started_at timestamptz NOT NULL,
    used integer NOT NULL
);
