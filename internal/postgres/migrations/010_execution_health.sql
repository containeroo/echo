-- Zero disables each optional limit. New settings are snapshotted on execution start.
ALTER TABLE signals ADD COLUMN runtime_warning_ns bigint NOT NULL DEFAULT 0 CHECK (runtime_warning_ns >= 0);
ALTER TABLE signals ADD COLUMN heartbeat_timeout_ns bigint NOT NULL DEFAULT 0 CHECK (heartbeat_timeout_ns >= 0);
ALTER TABLE signals ADD COLUMN progress_timeout_ns bigint NOT NULL DEFAULT 0 CHECK (progress_timeout_ns >= 0);
ALTER TABLE signals ADD CONSTRAINT signals_runtime_warning_limit CHECK (runtime_warning_ns = 0 OR max_runtime_ns = 0 OR runtime_warning_ns < max_runtime_ns);

ALTER TABLE signal_runs ADD COLUMN warning_deadline timestamptz;
ALTER TABLE signal_runs ADD COLUMN warned_at timestamptz;
ALTER TABLE signal_runs ADD COLUMN heartbeat_timeout_ns bigint NOT NULL DEFAULT 0 CHECK (heartbeat_timeout_ns >= 0);
ALTER TABLE signal_runs ADD COLUMN progress_timeout_ns bigint NOT NULL DEFAULT 0 CHECK (progress_timeout_ns >= 0);
ALTER TABLE signal_runs ADD COLUMN heartbeat_deadline timestamptz;
ALTER TABLE signal_runs ADD COLUMN progress_deadline timestamptz;
ALTER TABLE signal_runs ADD COLUMN last_heartbeat_at timestamptz;
ALTER TABLE signal_runs ADD COLUMN last_progress_at timestamptz;
ALTER TABLE signal_runs ADD COLUMN progress_message text NOT NULL DEFAULT '' CHECK (octet_length(progress_message) <= 2048);
ALTER TABLE signal_runs ADD COLUMN timeout_reason text NOT NULL DEFAULT '';
ALTER TABLE signal_runs DROP CONSTRAINT signal_runs_outcome_check;
ALTER TABLE signal_runs ADD CONSTRAINT signal_runs_outcome_check CHECK (outcome IN ('running', 'success', 'failed', 'timed_out', 'stalled'));
CREATE INDEX signal_runs_warning_deadline ON signal_runs (warning_deadline, signal_id) WHERE outcome = 'running' AND warned_at IS NULL;
CREATE INDEX signal_runs_failure_deadline ON signal_runs ((least(deadline, heartbeat_deadline, progress_deadline)), signal_id) WHERE outcome = 'running';

ALTER TABLE signal_events DROP CONSTRAINT signal_events_kind_check;
ALTER TABLE signal_events ADD CONSTRAINT signal_events_kind_check CHECK (kind IN ('ping', 'missing', 'restored', 'started', 'failure', 'paused', 'resumed', 'runtime_warning'));
