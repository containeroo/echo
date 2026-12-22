-- Check eligibility before entering PL/pgSQL on the first ping or explicit start.
CREATE OR REPLACE TRIGGER initialize_signal_history
BEFORE INSERT OR UPDATE ON signal_state
FOR EACH ROW
WHEN (
    NEW.history_since IS NULL
    AND (NEW.last_ping IS NOT NULL OR NEW.armed_at IS NOT NULL)
)
EXECUTE FUNCTION initialize_signal_history();

-- Separate inserts because only updates can inspect OLD in a trigger condition.
-- AFTER conditions see the history timestamp set by initialize_signal_history.
CREATE TRIGGER record_monitoring_start_insert
AFTER INSERT ON signal_state
FOR EACH ROW
WHEN (NEW.history_since IS NOT NULL)
EXECUTE FUNCTION record_monitoring_start();

CREATE OR REPLACE TRIGGER record_monitoring_start
AFTER UPDATE ON signal_state
FOR EACH ROW
WHEN (OLD.history_since IS NULL AND NEW.history_since IS NOT NULL)
EXECUTE FUNCTION record_monitoring_start();

-- A newly inserted state can introduce a check or a timed pause deadline.
CREATE TRIGGER signal_schedule_changed_insert
AFTER INSERT ON signal_state
FOR EACH ROW
WHEN (NEW.next_check_at IS NOT NULL OR NEW.pause_until IS NOT NULL)
EXECUTE FUNCTION wake_echo_signal_schedule();

-- Ordinary pings advance the exact deadline but usually retain the indexed check.
-- The function still decides whether a changed deadline or resume needs a wakeup.
CREATE OR REPLACE TRIGGER signal_schedule_changed
AFTER UPDATE ON signal_state
FOR EACH ROW
WHEN (
    OLD.next_check_at IS DISTINCT FROM NEW.next_check_at
    OR OLD.pause_mode IS DISTINCT FROM NEW.pause_mode
    OR OLD.pause_until IS DISTINCT FROM NEW.pause_until
)
EXECUTE FUNCTION wake_echo_signal_schedule();
