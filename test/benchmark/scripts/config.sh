#!/bin/sh
# Shared fixture defaults and preflight validation.
# Sourced by run.sh; do not execute directly.

# Workload
signals=${BENCH_SIGNALS:-10000}
concurrency=${BENCH_CONCURRENCY:-64}
duration=${BENCH_DURATION:-30s}
warmup=${BENCH_WARMUP:-5s}
client_location=${BENCH_CLIENT_LOCATION:-host}
outage_signals=${BENCH_OUTAGE_SIGNALS:-0}
expected_batch_size=${BENCH_EXPECTED_BATCH_SIZE:-0}
scheduler_batch_size=${BENCH_SCHEDULER_BATCH_SIZE:-256}

# Deployment
replicas=${BENCH_REPLICAS:-1}
layout=${BENCH_LAYOUT:-combined}
db_connections=${BENCH_DB_CONNECTIONS:-32}
postgres_image=${BENCH_POSTGRES_IMAGE:-postgres:19}
cpus=${BENCH_CPUS:-}
memory=${BENCH_MEMORY:-}
wal_compression=${BENCH_WAL_COMPRESSION:-}
max_wal_size=${BENCH_MAX_WAL_SIZE:-}
checkpoint_timeout=${BENCH_CHECKPOINT_TIMEOUT:-}
keep_database=${BENCH_KEEP_DATABASE:-false}

# History fixtures
history_per_signal=${BENCH_HISTORY_PER_SIGNAL:-0}
expired_history_per_signal=${BENCH_EXPIRED_HISTORY_PER_SIGNAL:-0}
event_age_index=${BENCH_EVENT_AGE_INDEX:-btree}
ping_history_limit=${BENCH_PING_HISTORY_LIMIT:-0}

# Ingestion
ingestion_batch_size=${BENCH_INGESTION_BATCH_SIZE:-64}
ingestion_batch_delay=${BENCH_INGESTION_BATCH_DELAY:-2ms}
ingestion_workers=${BENCH_INGESTION_WORKERS:-2}
ingestion_queue_size=${BENCH_INGESTION_QUEUE_SIZE:-4096}

# Diagnostics
diagnostics=${BENCH_DIAGNOSTICS:-false}
diagnostics_interval=${BENCH_DIAGNOSTICS_INTERVAL:-1s}
analyze_after_warmup=${BENCH_ANALYZE_AFTER_WARMUP:-false}
explain=${BENCH_EXPLAIN:-false}
explain_sample_rate=${BENCH_EXPLAIN_SAMPLE_RATE:-0.001}
profile_mode=${BENCH_PROFILE:-off}
profile_duration=${BENCH_PROFILE_DURATION:-20s}

# Output
results_dir=${BENCH_RESULTS_DIR:-test/benchmark/results}
output=${BENCH_OUTPUT:-}
summary=${BENCH_SUMMARY:-false}
round=${BENCH_ROUND:-}

# Bound fixture size and concurrency before allocating Docker resources.
bounded_integer() {
  case "$2" in
  '' | *[!0-9]*)
    printf '%s must be an integer\n' "$1" >&2; exit 2
    ;;
  esac
  if ! [ "$2" -ge "$3" ] || ! [ "$2" -le "$4" ]; then
    printf '%s must be between %s and %s\n' "$1" "$3" "$4" >&2
    exit 2
  fi
}

# Validate an explicit boolean without silently accepting typos.
boolean() {
  case "$2" in
  true | false) ;;
  *)
    printf '%s must be true or false\n' "$1" >&2; exit 2
    ;;
  esac
}

# Check workload settings before allocating resources.
validate_workload() {
  case "$client_location" in
  host | docker) ;;
  *)
    printf 'BENCH_CLIENT_LOCATION must be host or docker\n' >&2; exit 2
    ;;
  esac
  bounded_integer BENCH_SCHEDULER_BATCH_SIZE "$scheduler_batch_size" 1 1024
  bounded_integer BENCH_EXPECTED_BATCH_SIZE "$expected_batch_size" 0 1000000
  bounded_integer BENCH_OUTAGE_SIGNALS "$outage_signals" 0 1000000
  bounded_integer BENCH_SIGNALS "$signals" 1 1000000
  bounded_integer BENCH_CONCURRENCY "$concurrency" 1 4096
}

# Check deployment settings before allocating resources.
validate_deployment() {
  bounded_integer BENCH_DB_CONNECTIONS "$db_connections" 4 90
  boolean BENCH_KEEP_DATABASE "$keep_database"
  case "$wal_compression" in
  '' | off | on | pglz | lz4 | zstd) ;;
  *)
    printf 'Invalid BENCH_WAL_COMPRESSION\n' >&2; exit 2
    ;;
  esac
  bounded_integer BENCH_REPLICAS "$replicas" 1 16
  case "$layout" in
  combined) ;;
  split) if [ "$replicas" -lt 3 ]; then
    printf 'split layout requires at least three Echo processes\n' >&2; exit 2
  fi ;;
  *)
    printf 'BENCH_LAYOUT must be combined or split\n' >&2; exit 2
    ;;
  esac
  if [ $((db_connections % replicas)) -ne 0 ] || [ $((db_connections / replicas)) -lt 4 ]; then
    printf 'The total pool budget must divide evenly with at least four connections per replica\n' >&2
    exit 2
  fi
  pool_per_replica=$((db_connections / replicas))
}

# Check history settings before allocating resources.
validate_history() {
  bounded_integer BENCH_PING_HISTORY_LIMIT "$ping_history_limit" 0 1000000
  bounded_integer BENCH_HISTORY_PER_SIGNAL "$history_per_signal" 0 1000
  bounded_integer BENCH_EXPIRED_HISTORY_PER_SIGNAL "$expired_history_per_signal" 0 1000
  case "$event_age_index" in
  btree | brin) ;;
  *)
    printf 'BENCH_EVENT_AGE_INDEX must be btree or brin\n' >&2; exit 2
    ;;
  esac
  if [ "$expired_history_per_signal" -gt 0 ] && [ "$ping_history_limit" -gt 0 ]; then
    printf 'Expired-history fixtures require BENCH_PING_HISTORY_LIMIT=0 to isolate age pruning\n' >&2; exit 2
  fi
  if ! awk -v signals="$signals" -v history="$history_per_signal" -v expired="$expired_history_per_signal" 'BEGIN { exit !(signals * (history + expired) <= 10000000) }'; then
    printf 'Seeded ping history is limited to 10000000 rows\n' >&2
    exit 2
  fi
}

# Check ingestion settings before allocating resources.
validate_ingestion() {
  bounded_integer BENCH_INGESTION_BATCH_SIZE "$ingestion_batch_size" 0 128
  bounded_integer BENCH_INGESTION_WORKERS "$ingestion_workers" 1 32
  bounded_integer BENCH_INGESTION_QUEUE_SIZE "$ingestion_queue_size" 1 65536
  if [ "$ingestion_queue_size" -lt "$ingestion_batch_size" ]; then
    printf 'Ingestion queue must accommodate one batch\n' >&2; exit 2
  fi
}

# Check diagnostics settings before allocating resources.
validate_diagnostics() {
  boolean BENCH_ANALYZE_AFTER_WARMUP "$analyze_after_warmup"
  boolean BENCH_EXPLAIN "$explain"
  if [ "$explain" = true ]; then
    if ! awk -v rate="$explain_sample_rate" 'BEGIN { exit !(rate ~ /^[0-9]+([.][0-9]+)?$/ && rate > 0 && rate <= 1) }'; then
      printf 'BENCH_EXPLAIN_SAMPLE_RATE must be a decimal greater than zero and at most one\n' >&2
      exit 2
    fi
  fi
  boolean BENCH_DIAGNOSTICS "$diagnostics"
}

# Validate the optional runtime profile before allocating fixture resources.
validate_profile() (
  case "$profile_mode" in
  off) return ;;
  cpu | allocs | heap | mutex | block | trace) ;;
  *)
    printf 'BENCH_PROFILE must be off, cpu, allocs, heap, mutex, block or trace\n' >&2; exit 2
    ;;
  esac
  case "$profile_duration" in
  *s) profile_seconds=${profile_duration%s} ;;
  *)
    printf 'BENCH_PROFILE_DURATION must be whole seconds (for example 20s)\n' >&2; exit 2
    ;;
  esac
  maximum=60
  if [ "$profile_mode" = trace ]; then maximum=10; fi
  bounded_integer BENCH_PROFILE_DURATION "$profile_seconds" 1 "$maximum"
)

# Validate the optional suite position before allocating fixture resources.
validate_round() (
  case "$round" in
  '') return ;;
  */*) ;;
  *)
    printf 'BENCH_ROUND must have the form current/total (for example 1/6)\n' >&2; exit 2
    ;;
  esac
  current=${round%/*}
  total=${round##*/}
  bounded_integer BENCH_ROUND-current "$current" 1 1000000
  bounded_integer BENCH_ROUND-total "$total" 1 1000000
  if [ "$current" -gt "$total" ]; then
    printf 'BENCH_ROUND current must not exceed total\n' >&2
    exit 2
  fi
)

# Validate the complete fixture configuration before any Docker resources exist.
validate_config() {
  validate_round
  validate_workload
  validate_deployment
  validate_history
  validate_ingestion
  validate_diagnostics
  validate_profile
  validate_output
}

# Keep reports inside the configured results directory.
validate_output() {
  boolean BENCH_SUMMARY "$summary"
  case "$output" in
  . | .. | */*)
    printf 'BENCH_OUTPUT must be a filename within %s\n' "$results_dir" >&2; exit 2
    ;;
  esac
}
