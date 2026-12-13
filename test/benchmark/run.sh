#!/bin/sh
# Measure HTTP ping throughput using a fresh Echo image and disposable PostgreSQL database.
set -eu

signals=${BENCH_SIGNALS:-10000}
concurrency=${BENCH_CONCURRENCY:-64}
duration=${BENCH_DURATION:-30s}
warmup=${BENCH_WARMUP:-5s}
db_connections=${BENCH_DB_CONNECTIONS:-32}
replicas=${BENCH_REPLICAS:-1}
layout=${BENCH_LAYOUT:-combined}
postgres_image=${BENCH_POSTGRES_IMAGE:-postgres:19}
outage_signals=${BENCH_OUTAGE_SIGNALS:-0}
expected_batch_size=${BENCH_EXPECTED_BATCH_SIZE:-0}
diagnostics=${BENCH_DIAGNOSTICS:-false}
keep_database=${BENCH_KEEP_DATABASE:-false}
history_per_signal=${BENCH_HISTORY_PER_SIGNAL:-0}
expired_history_per_signal=${BENCH_EXPIRED_HISTORY_PER_SIGNAL:-0}
event_age_index=${BENCH_EVENT_AGE_INDEX:-btree}
ping_history_limit=${BENCH_PING_HISTORY_LIMIT:-0}
analyze_after_warmup=${BENCH_ANALYZE_AFTER_WARMUP:-false}
explain=${BENCH_EXPLAIN:-false}
explain_sample_rate=${BENCH_EXPLAIN_SAMPLE_RATE:-0.001}
ingestion_batch_size=${BENCH_INGESTION_BATCH_SIZE:-0}
ingestion_batch_delay=${BENCH_INGESTION_BATCH_DELAY:-2ms}
ingestion_workers=${BENCH_INGESTION_WORKERS:-4}
ingestion_queue_size=${BENCH_INGESTION_QUEUE_SIZE:-4096}
profile_mode=${BENCH_PROFILE:-off}
profile_duration=${BENCH_PROFILE_DURATION:-20s}
round=${BENCH_ROUND:-}
profile_token=""
profile_url=""

# Bound fixture size and concurrency before allocating Docker resources.
positive_integer() {
  case "$2" in
    ''|*[!0-9]*) printf '%s must be an integer\n' "$1" >&2; exit 2 ;;
  esac
  if ! [ "$2" -ge "$3" ] || ! [ "$2" -le "$4" ]; then
    printf '%s must be between %s and %s\n' "$1" "$3" "$4" >&2
    exit 2
  fi
}
validate_config() {
  positive_integer BENCH_INGESTION_BATCH_SIZE "$ingestion_batch_size" 0 128
  positive_integer BENCH_INGESTION_WORKERS "$ingestion_workers" 1 32
  positive_integer BENCH_INGESTION_QUEUE_SIZE "$ingestion_queue_size" 1 65536
  if [ "$ingestion_queue_size" -lt "$ingestion_batch_size" ]; then
    printf 'Ingestion queue must accommodate one batch\n' >&2; exit 2
  fi
  case "$analyze_after_warmup" in
    true|false) ;;
    *) printf 'BENCH_ANALYZE_AFTER_WARMUP must be true or false\n' >&2; exit 2 ;;
  esac
  case "$explain" in
    true|false) ;;
    *) printf 'BENCH_EXPLAIN must be true or false\n' >&2; exit 2 ;;
  esac
  if [ "$explain" = true ]; then
    if ! awk -v rate="$explain_sample_rate" 'BEGIN { exit !(rate ~ /^[0-9]+([.][0-9]+)?$/ && rate > 0 && rate <= 1) }'; then
      printf 'BENCH_EXPLAIN_SAMPLE_RATE must be a decimal greater than zero and at most one\n' >&2
      exit 2
    fi
  fi
  positive_integer BENCH_PING_HISTORY_LIMIT "$ping_history_limit" 0 1000000
  positive_integer BENCH_HISTORY_PER_SIGNAL "$history_per_signal" 0 1000
  positive_integer BENCH_EXPIRED_HISTORY_PER_SIGNAL "$expired_history_per_signal" 0 1000
  case "$event_age_index" in
    btree|brin) ;;
    *) printf 'BENCH_EVENT_AGE_INDEX must be btree or brin\n' >&2; exit 2 ;;
  esac
  if [ "$expired_history_per_signal" -gt 0 ] && [ "$ping_history_limit" -gt 0 ]; then
    printf 'Expired-history fixtures require BENCH_PING_HISTORY_LIMIT=0 to isolate age pruning\n' >&2; exit 2
  fi
  case "$keep_database" in
    true|false) ;;
    *) printf 'BENCH_KEEP_DATABASE must be true or false\n' >&2; exit 2 ;;
  esac
  case "$diagnostics" in
    true|false) ;;
    *) printf 'BENCH_DIAGNOSTICS must be true or false\n' >&2; exit 2 ;;
  esac
  positive_integer BENCH_EXPECTED_BATCH_SIZE "$expected_batch_size" 0 1000000
  positive_integer BENCH_OUTAGE_SIGNALS "$outage_signals" 0 1000000
  positive_integer BENCH_SIGNALS "$signals" 1 1000000
  if ! awk -v signals="$signals" -v history="$history_per_signal" -v expired="$expired_history_per_signal" 'BEGIN { exit !(signals * (history + expired) <= 10000000) }'; then
    printf 'Seeded ping history is limited to 10000000 rows\n' >&2
    exit 2
  fi
  positive_integer BENCH_CONCURRENCY "$concurrency" 1 4096
  positive_integer BENCH_DB_CONNECTIONS "$db_connections" 4 90

  positive_integer BENCH_REPLICAS "$replicas" 1 16
  case "$layout" in
    combined) ;;
    split) if [ "$replicas" -lt 3 ]; then printf 'split layout requires at least three Echo processes\n' >&2; exit 2; fi ;;
    *) printf 'BENCH_LAYOUT must be combined or split\n' >&2; exit 2 ;;
  esac
  if [ $((db_connections % replicas)) -ne 0 ] || [ $((db_connections / replicas)) -lt 4 ]; then
    printf 'The total pool budget must divide evenly with at least four connections per replica\n' >&2
    exit 2
  fi
  pool_per_replica=$((db_connections / replicas))
}

# Validate the optional runtime profile before allocating fixture resources.
validate_profile() {
  case "$profile_mode" in
    off) return ;;
    cpu|allocs|heap|mutex|block|trace) ;;
    *) printf 'BENCH_PROFILE must be off, cpu, allocs, heap, mutex, block or trace\n' >&2; exit 2 ;;
  esac
  case "$profile_duration" in
    *s) profile_seconds=${profile_duration%s} ;;
    *) printf 'BENCH_PROFILE_DURATION must be whole seconds (for example 20s)\n' >&2; exit 2 ;;
  esac
  maximum=60
  if [ "$profile_mode" = trace ]; then maximum=10; fi
  positive_integer BENCH_PROFILE_DURATION "$profile_seconds" 1 "$maximum"
}

# Validate the optional suite position before allocating fixture resources.
validate_round() {
  case "$round" in
    '') return ;;
    */*) ;;
    *) printf 'BENCH_ROUND must have the form current/total (for example 1/6)\n' >&2; exit 2 ;;
  esac
  current=${round%/*}
  total=${round##*/}
  positive_integer BENCH_ROUND-current "$current" 1 1000000
  positive_integer BENCH_ROUND-total "$total" 1 1000000
  if [ "$current" -gt "$total" ]; then
    printf 'BENCH_ROUND current must not exceed total\n' >&2
    exit 2
  fi
}

# Keep suite progress separate from measurement output and quiet for standalone runs.
round_progress() {
  if [ -n "$round" ]; then
    printf '[Round %s] %s\n' "$round" "$1"
  fi
}

validate_round
validate_config
validate_profile

# Retention is opt-in; normal throughput runs do not include cleanup.
maintenance_interval=8760h
if [ "$ping_history_limit" -gt 0 ]; then maintenance_interval=1m; fi

results_dir=${BENCH_RESULTS_DIR:-test/benchmark/results}
case "${BENCH_OUTPUT:-}" in
  .|..|*/*) printf 'BENCH_OUTPUT must be a filename within %s\n' "$results_dir" >&2; exit 2 ;;
esac
mkdir -p "$results_dir"
workdir=$(mktemp -d "${TMPDIR:-/tmp}/echo-benchmark.XXXXXXXX")
name=${workdir##*/}
output=${BENCH_OUTPUT:-$name.json}
postgres="$name-postgres"
apps=""
image="echo-benchmark:$name"

# Keep benchmark data, containers, images and network separate from make run.
cleanup() {
  status=$?
  trap - EXIT
  if [ "$status" -ne 0 ]; then
    for app in $apps; do docker logs --tail 40 "$app" >&2 || true; done
    docker logs --tail 20 "$postgres" >&2 || true
  fi
  for app in $apps; do docker rm -fv "$app" >/dev/null 2>&1 || true; done
  if [ "$explain" = true ]; then
    # Preserve sampled execution plans even when a diagnostic run fails.
    if docker logs --timestamps "$postgres" > "$workdir/postgres.log" 2>&1 &&
      mv "$workdir/postgres.log" "$results_dir/$output.postgres.log"; then
      printf '\nPostgreSQL execution plans: %s\n' "$results_dir/$output.postgres.log"
    else
      printf 'Unable to collect PostgreSQL execution plans\n' >&2
      if [ "$status" -eq 0 ]; then status=1; fi
    fi
  fi
  if [ "$status" -eq 0 ] && [ "$keep_database" = true ]; then
    # Leave only the database running for offline query-plan inspection.
    docker network disconnect "$name" "$postgres" >/dev/null 2>&1 || true
    printf '\nRetained benchmark database: %s\n' "$postgres"
    printf 'Inspect: docker exec -it %s psql -X -U postgres -d postgres\n' "$postgres"
    printf 'Cleanup: docker rm -fv %s\n' "$postgres"
  else
    docker rm -fv "$postgres" >/dev/null 2>&1 || true
  fi
  docker network rm "$name" >/dev/null 2>&1 || true
  docker image rm "$image" >/dev/null 2>&1 || true
  rm -rf "$workdir"
  if [ "$status" -eq 0 ]; then
    round_progress "Completed: $output"
  else
    round_progress "Failed (exit $status): $output" >&2
  fi
  exit "$status"
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

build_images() {
  printf 'Building benchmark client and current Echo source\n'
  go build -o "$workdir/load" ./test/benchmark/cmd/benchmark
  if [ "$profile_mode" = off ]; then
    docker build --tag "$image" .
  else
    docker build --tag "$image" --build-arg ECHO_COMMAND=echo-profile .
    profile_token=$(openssl rand -hex 32)
  fi
  docker network create "$name" >/dev/null
}

start_postgres() {
  # Only permit explicit, durability-preserving tuning settings in the disposable database.
  set --
  if [ -n "${BENCH_WAL_COMPRESSION:-}" ]; then
    case "$BENCH_WAL_COMPRESSION" in
      off|on|pglz|lz4|zstd) set -- "$@" -c "wal_compression=$BENCH_WAL_COMPRESSION" ;;
      *) printf 'Invalid BENCH_WAL_COMPRESSION\n' >&2; exit 2 ;;
    esac
  fi
  if [ -n "${BENCH_MAX_WAL_SIZE:-}" ]; then
    set -- "$@" -c "max_wal_size=$BENCH_MAX_WAL_SIZE"
  fi
  if [ -n "${BENCH_CHECKPOINT_TIMEOUT:-}" ]; then
    set -- "$@" -c "checkpoint_timeout=$BENCH_CHECKPOINT_TIMEOUT"
  fi
  libraries=""
  if [ "$diagnostics" = true ]; then libraries=pg_stat_statements; fi
  if [ "$explain" = true ]; then
    libraries="${libraries:+$libraries,}auto_explain"
    # Sample the actual application statements, including their buffer usage, without parameter values.
    set -- "$@" \
      -c auto_explain.log_min_duration=0 \
      -c auto_explain.log_analyze=on \
      -c auto_explain.log_buffers=on \
      -c auto_explain.log_timing=off \
      -c "auto_explain.sample_rate=$explain_sample_rate" \
      -c auto_explain.log_parameter_max_length=0 \
      -c log_autovacuum_min_duration=0
  fi
  if [ -n "$libraries" ]; then set -- "$@" -c "shared_preload_libraries=$libraries"; fi
  cgroup_namespace=""
  if [ "$diagnostics" = true ]; then cgroup_namespace=--cgroupns=private; fi
  docker run --detach --name "$postgres" --network "$name" --network-alias postgres ${cgroup_namespace:+"$cgroup_namespace"} \
    --env POSTGRES_PASSWORD=test "$postgres_image" postgres "$@" >/dev/null

  attempts=0
  until docker exec "$postgres" pg_isready -q -h 127.0.0.1 -U postgres -d postgres; do
    attempts=$((attempts + 1))
    if [ "$attempts" -ge 60 ]; then
      printf 'PostgreSQL did not become ready\n' >&2
      exit 1
    fi
    sleep 1
  done
}

create_diagnostics_extension() {
  if [ "$diagnostics" = true ]; then
    docker exec "$postgres" psql -X -q -v ON_ERROR_STOP=1 -U postgres -d postgres \
      -c 'CREATE EXTENSION IF NOT EXISTS pg_stat_statements'
  fi
}

start_replicas() {
  # Use production durability settings, real workers, and metrics; omit debug/access logs.
  setup_token=$(openssl rand -hex 32)
  encryption_key=$(openssl rand -base64 24)
  bases=""
  metrics_urls=""
  containers=""
  observer_metrics=""
  observer_containers=""
  replica=1
  while [ "$replica" -le "$replicas" ]; do
    app="$name-app-$replica"
    apps="${apps:+$apps }$app"
    role=server,ingestion,scheduler,dispatcher,maintenance
    if [ "$layout" = split ]; then
      role=ingestion
      if [ "$replica" -eq $((replicas - 1)) ]; then role=server; fi
      if [ "$replica" -eq "$replicas" ]; then role=scheduler,dispatcher,maintenance; fi
    fi
    set --
    if [ -n "${BENCH_CPUS:-}" ]; then set -- "$@" --cpus "$BENCH_CPUS"; fi
    if [ -n "${BENCH_MEMORY:-}" ]; then set -- "$@" --memory "$BENCH_MEMORY"; fi
    if [ "$profile_mode" != off ] && [ "$replica" -eq 1 ]; then
      set -- "$@" --publish 127.0.0.1::6060 \
        --env "ECHO_BENCHMARK_PROFILE_MODE=$profile_mode" \
        --env "ECHO_BENCHMARK_PROFILE_TOKEN=$profile_token"
    fi
    docker run --detach --name "$app" --network "$name" "$@" \
      --publish 127.0.0.1::8080 --publish 127.0.0.1::8081 \
      --env ECHO__DATABASE_URL='postgres://postgres:test@postgres:5432/postgres?sslmode=disable' \
      --env ECHO__DATABASE_MAX_CONNS="$pool_per_replica" \
      --env ECHO__SETUP_TOKEN="$setup_token" \
      --env ECHO__RECEIVER_ENCRYPTION_KEY="$encryption_key" \
      --env ECHO__METRICS=true \
      --env ECHO__MAINTENANCE_INTERVAL="$maintenance_interval" \
      --env ECHO__PING_HISTORY_LIMIT="$ping_history_limit" \
      --env ECHO__INGESTION_BATCH_SIZE="$ingestion_batch_size" \
      --env ECHO__INGESTION_BATCH_DELAY="$ingestion_batch_delay" \
      --env ECHO__INGESTION_WORKERS="$ingestion_workers" \
      --env ECHO__INGESTION_QUEUE_SIZE="$ingestion_queue_size" \
      --env ECHO__ROLES="$role" \
      "$image" >/dev/null
    app_address=$(docker port "$app" 8080/tcp)
    management_address=$(docker port "$app" 8081/tcp)
    if [ "$profile_mode" != off ] && [ "$replica" -eq 1 ]; then
      profile_address=$(docker port "$app" 6060/tcp)
      profile_url="http://$profile_address"
    fi
    base="http://$app_address"
    management="http://$management_address"

    attempts=0
    until curl --fail --silent --max-time 2 "$management/readyz" >/dev/null; do
      attempts=$((attempts + 1))
      if [ "$attempts" -ge 60 ]; then
        printf 'Echo did not become ready\n' >&2
        exit 1
      fi
      sleep 1
    done

    if [ "$role" = server ] || [ "$role" = scheduler,dispatcher,maintenance ]; then
      observer_metrics="${observer_metrics:+$observer_metrics,}$management/metrics"
      observer_containers="${observer_containers:+$observer_containers,}$app"
    else
      bases="${bases:+$bases,}$base"
      metrics_urls="${metrics_urls:+$metrics_urls,}$management/metrics"
      containers="${containers:+$containers,}$app"
    fi
    replica=$((replica + 1))
  done
}

seed_signals() {
  # Seed healthy, unprotected interval signals in one transaction after real migrations.
  # No receivers are assigned; the scheduler still sees all active deadlines.
  printf 'Seeding %s signals (database pool: %s, PostgreSQL: %s)\n' "$signals" "$db_connections" "$postgres_image"
  docker exec -i "$postgres" psql -X -qAt -v ON_ERROR_STOP=1 -v signals="$signals" -U postgres -d postgres > "$workdir/ids" <<'SQL'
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
SQL
  if [ "$(wc -l < "$workdir/ids" | tr -d '[:space:]')" -ne "$signals" ]; then
    printf 'Seed returned an unexpected number of signal IDs\n' >&2
    exit 1
  fi
}

# Change only the disposable database, never the production schema.
configure_event_age_index() {
  if [ "$event_age_index" = brin ]; then
    printf 'Testing BRIN instead of the global event age B-tree\n'
    docker exec -i "$postgres" psql -X -q -v ON_ERROR_STOP=1 -U postgres -d postgres \
      < test/benchmark/event-age-brin.sql
  fi
}

# Seed old events first to approximate chronological physical insertion, then recent events.
seed_history_population() {
  if [ "$1" -eq 0 ]; then return; fi
  printf 'Seeding %s ordinary ping events per signal (%s days old)\n' "$1" "$2"
  docker exec -i "$postgres" psql -X -q -v ON_ERROR_STOP=1 \
    -v history_per_signal="$1" -v history_age_days="$2" -U postgres -d postgres \
    < test/benchmark/seed-history.sql
}

seed_history() {
  seed_history_population "$expired_history_per_signal" 31
  seed_history_population "$history_per_signal" 0
  if [ "$event_age_index" = brin ]; then
    # Start with summarized seeded ranges, as a BRIN build on existing history would.
    docker exec "$postgres" psql -X -q -v ON_ERROR_STOP=1 -U postgres -d postgres \
      -c "SELECT brin_summarize_new_values('signal_events_retention_brin'::regclass)"
  fi

  # Refresh statistics only after the complete fixture is present.
  docker exec "$postgres" psql -X -q -v ON_ERROR_STOP=1 -U postgres -d postgres \
    -c 'ANALYZE signals; ANALYZE signal_state; ANALYZE signal_events; ANALYZE signal_runs;'
}

seed_outage_signals() {
  # Outage signals remain waiting until the measured load generator arms them together.
  if [ "$outage_signals" -gt 0 ]; then
    printf 'Seeding %s additional waiting outage signals\n' "$outage_signals"
    docker exec -i "$postgres" psql -X -qAt -v ON_ERROR_STOP=1 -v signals="$outage_signals" -U postgres -d postgres <<'SQL'
WITH owner AS (
    INSERT INTO groups (name, slug) VALUES ('Benchmark outage', 'benchmark-outage') RETURNING id
)
INSERT INTO signals (group_id, title, slug, expected_every_ns, grace_period_ns)
SELECT owner.id, 'Outage ' || n, 'outage-' || n, 86400000000000, 3600000000000
FROM owner CROSS JOIN generate_series(1, :signals::integer) AS n;
ANALYZE signals; ANALYZE signal_state;
SQL
  fi
}

has_leader() {
  for app in $apps; do
    address=$(docker port "$app" 8081/tcp)
    if curl --fail --silent --max-time 5 "http://$address/metrics" | grep -q '^echo_worker_leader 1$'; then return 0; fi
  done
  return 1
}

wait_for_leader() {
  # Wait for the normal scheduler to acquire leadership before collecting measurements.
  attempts=0
  until has_leader; do
    attempts=$((attempts + 1))
    if [ "$attempts" -ge 60 ]; then
      printf 'Echo worker did not become ready\n' >&2
      exit 1
    fi
    sleep 1
  done
}

run_benchmark() {
  # The load generator captures diagnostics around the measured phase, excluding warmup.
  revision=$(git rev-parse HEAD 2>/dev/null || printf unknown)
  if [ -n "$(git status --porcelain 2>/dev/null)" ]; then
    revision="$revision-dirty"
  fi
  printf 'Echo: %s | Management: %s\n' "$bases" "$metrics_urls"
  set --
  if [ -n "$observer_metrics" ]; then
    set -- --observer-metrics-url "$observer_metrics" --observer-containers "$observer_containers"
  fi
  if [ "$diagnostics" = true ]; then
    set -- "$@" --diagnostics-interval "${BENCH_DIAGNOSTICS_INTERVAL:-1s}"
  fi
  if [ "$analyze_after_warmup" = true ]; then set -- "$@" --analyze-after-warmup=true; fi
  if [ "$explain" = true ]; then set -- "$@" --explain-sample-rate "$explain_sample_rate"; fi
  if [ "$profile_mode" != off ]; then
    printf 'Runtime profiling: %s, %s, first ingestion replica (diagnostic run)\n' "$profile_mode" "$profile_duration"
    set -- "$@" --profile-mode "$profile_mode" --profile-url "$profile_url" --profile-duration "$profile_duration"
  fi
  ECHO_BENCHMARK_PROFILE_TOKEN="$profile_token" "$workdir/load" --url "$bases" --metrics-url "$metrics_urls" --ids "$workdir/ids" \
    --concurrency "$concurrency" --duration "$duration" --warmup "$warmup" \
    --echo-container "$containers" \
    --postgres-container "$postgres" --postgres-image "$postgres_image" \
    --database-connections "$db_connections" --history-per-signal "$history_per_signal" \
    --ping-history-limit "$ping_history_limit" \
    --expired-history-per-signal "$expired_history_per_signal" --event-age-index "$event_age_index" \
    --ingestion-batch-size "$ingestion_batch_size" --ingestion-batch-delay "$ingestion_batch_delay" \
    --ingestion-workers "$ingestion_workers" --ingestion-queue-size "$ingestion_queue_size" \
    --outage-signals "$outage_signals" --expected-batch-size "$expected_batch_size" \
    --revision "$revision" --topology "$layout" --process-count "$replicas" \
    --cpus-per-process "${BENCH_CPUS:-}" --memory-per-process "${BENCH_MEMORY:-}" \
    --output "$results_dir/$output" "$@"
}

round_progress "Starting: $output"
build_images
round_progress "Starting PostgreSQL and Echo"
start_postgres
create_diagnostics_extension
start_replicas
round_progress "Preparing benchmark fixture"
configure_event_age_index
seed_signals
seed_history
seed_outage_signals
wait_for_leader
round_progress "Running: $output (warmup $warmup, measurement $duration)"
run_benchmark
