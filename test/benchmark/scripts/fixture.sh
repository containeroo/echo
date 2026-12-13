#!/bin/sh
# Populate the migrated database with benchmark-only data.
# Sourced by run.sh; do not execute directly.

# Execute SQL against the isolated fixture and stop on the first SQL error.
fixture_sql() {
  docker exec -i "$postgres" psql -X -q -v ON_ERROR_STOP=1 -U postgres -d postgres "$@"
}

# Execute a single fixture command without attaching the caller's stdin.
fixture_query() {
  docker exec "$postgres" psql -X -q -v ON_ERROR_STOP=1 -U postgres -d postgres -c "$1"
}

# Seed healthy interval signals and capture their permanent UUIDs.
seed_signals() {
  # Seed healthy, unprotected interval signals in one transaction after real migrations.
  # No receivers are assigned; the scheduler still sees all active deadlines.
  printf 'Seeding %s signals (database pool: %s, PostgreSQL: %s)\n' "$signals" "$db_connections" "$postgres_image"
  fixture_sql -At -v signals="$signals" > "$workdir/ids" < "$benchmark_dir/sql/seed-signals.sql"
  if [ "$(wc -l < "$workdir/ids" | tr -d '[:space:]')" -ne "$signals" ]; then
    printf 'Seed returned an unexpected number of signal IDs\n' >&2
    exit 1
  fi
}

# Change only the disposable database, never the production schema.
configure_event_age_index() {
  if [ "$event_age_index" = brin ]; then
    printf 'Testing BRIN instead of the global event age B-tree\n'
    fixture_sql \
      < "$benchmark_dir/sql/event-age-brin.sql"
  fi
}

# Seed old events first to approximate chronological physical insertion, then recent events.
seed_history_population() {
  if [ "$1" -eq 0 ]; then return; fi
  printf 'Seeding %s ordinary ping events per signal (%s days old)\n' "$1" "$2"
  fixture_sql -v history_per_signal="$1" -v history_age_days="$2" \
    < "$benchmark_dir/sql/seed-history.sql"
}

# Prepare both history populations and refresh planner statistics.
seed_history() {
  seed_history_population "$expired_history_per_signal" 31
  seed_history_population "$history_per_signal" 0
  if [ "$event_age_index" = brin ]; then
    # Start with summarized seeded ranges, as a BRIN build on existing history would.
    fixture_query "SELECT brin_summarize_new_values('signal_events_retention_brin'::regclass)"
  fi

  # Refresh statistics only after the complete fixture is present.
  fixture_query 'ANALYZE signals; ANALYZE signal_state; ANALYZE signal_events; ANALYZE signal_runs;'
}

# Seed the waiting population for the scheduler workload.
seed_outage_signals() {
  # Outage signals remain waiting until the measured load generator arms them together.
  if [ "$outage_signals" -gt 0 ]; then
    printf 'Seeding %s additional waiting outage signals\n' "$outage_signals"
    fixture_sql -At -v signals="$outage_signals" < "$benchmark_dir/sql/seed-outage-signals.sql"
  fi
}
