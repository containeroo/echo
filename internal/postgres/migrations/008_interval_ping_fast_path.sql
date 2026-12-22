-- INSERT has no previous deadline to reuse.
CREATE TRIGGER maintain_signal_check_insert
BEFORE INSERT ON signal_state
FOR EACH ROW
EXECUTE FUNCTION maintain_signal_check();

-- An existing check is no later than the old exact deadline. With the same
-- interval and grace, advancing last_ping can only move that deadline later.
-- The generated schedule_deadline and both check constraints still apply.
CREATE OR REPLACE TRIGGER maintain_signal_check
BEFORE UPDATE ON signal_state
FOR EACH ROW
WHEN (
    NEW.schedule_every_ns = 0
    OR NEW.schedule_every_ns <> OLD.schedule_every_ns
    OR NEW.schedule_grace_ns <> OLD.schedule_grace_ns
    OR NEW.alerting
    OR NEW.pause_mode <> ''
    OR OLD.next_check_at IS NULL
    OR NEW.next_check_at IS DISTINCT FROM OLD.next_check_at
    OR OLD.schedule_anchor IS NOT NULL
    OR NEW.schedule_anchor IS NOT NULL
    OR OLD.last_ping IS NULL
    OR NEW.last_ping IS NULL
    OR NEW.last_ping < OLD.last_ping
)
EXECUTE FUNCTION maintain_signal_check();
