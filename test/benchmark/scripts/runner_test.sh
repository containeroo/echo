#!/bin/sh
# Exercise the real fixture runner with mocked external commands; never start Docker.
set -eu

benchmark_dir=$(CDPATH= cd "$(dirname "$0")/.." && pwd)
test_dir=$(mktemp -d "${TMPDIR:-/tmp}/echo-benchmark-test.XXXXXXXX")
trap 'rm -rf "$test_dir"' EXIT
trap 'exit 1' HUP INT TERM
mkdir -p "$test_dir/bin" "$test_dir/work"

# The build mock installs a load generator that records its arguments and exit status.
cat > "$test_dir/bin/go" <<'MOCK'
#!/bin/sh
set -eu
[ "$1" = build ] && [ "$2" = -o ]
printf '%s\n' 'build client' >> "$TRACE"
if [ "${MOCK_SOURCE_CHANGE:-0}" = 1 ]; then touch "$TRACE.changed"; fi
cat > "$3" <<'LOAD'
#!/bin/sh
set -eu
printf '%s\n' 'load' "$@" >> "$TRACE"
exit "${MOCK_LOAD_EXIT:-0}"
LOAD
chmod +x "$3"
MOCK

# The Docker mock records fixture inputs and emits the same ID/readiness shape as the real commands.
cat > "$test_dir/bin/docker" <<'MOCK'
#!/bin/sh
set -eu
printf 'docker %s\n' "$*" >> "$TRACE"
case "$1" in
  port)
    case "$2" in
      *-app-1) port=100 ;;
      *-app-2) port=200 ;;
      *-app-3) port=300 ;;
      *) exit 1 ;;
    esac
    case "$3" in
      8080/tcp) printf '127.0.0.1:%s80\n' "$port" ;;
      8081/tcp) printf '127.0.0.1:%s81\n' "$port" ;;
      6060/tcp) printf '127.0.0.1:%s60\n' "$port" ;;
      *) exit 1 ;;
    esac
    ;;
  exec)
    if [ "$2" = -i ]; then
      sql=$(cat)
      printf '%s\n' "$sql" >> "$TRACE"
      case "$sql" in
        *'SELECT id FROM seeded;'*)
          [ "${MOCK_SEED_FAIL:-0}" = 0 ] || exit 9
          printf '%s\n' '00000000-0000-4000-8000-000000000001' '00000000-0000-4000-8000-000000000002'
          ;;
      esac
    fi
    ;;
  logs) printf 'mock PostgreSQL or Echo logs\n' ;;
esac
MOCK

cat > "$test_dir/bin/curl" <<'MOCK'
#!/bin/sh
printf 'echo_worker_leader 1\n'
MOCK

# Never invoke the real credential generator or inspect the checkout's revision in a mock run.
cat > "$test_dir/bin/openssl" <<'MOCK'
#!/bin/sh
printf 'mock-benchmark-credential\n'
MOCK
cat > "$test_dir/bin/git" <<'MOCK'
#!/bin/sh
case "$1" in
  rev-parse) printf 'mock-revision\n' ;;
  diff) if [ -e "$TRACE.changed" ]; then printf changed; fi ;;
  status|ls-files) ;;
  *) exit 1 ;;
esac
MOCK
chmod +x "$test_dir/bin/"*

# Fail with enough context to diagnose an orchestration regression.
fail() {
  printf 'Runner test failed: %s\n' "$1" >&2
  cat "$test_dir/stdout" "$test_dir/trace" >&2
  exit 1
}

# Assert a fixed substring is present in a captured command or output log.
contains() {
  grep -F -q -- "$2" "$1" || fail "missing $2"
}

# Assert a fixed substring was not emitted.
excludes() {
  if grep -F -q -- "$2" "$1"; then fail "unexpected $2"; fi
}

# Run each test with isolated environment defaults, including any caller BENCH_* overrides.
run() {
  expected=$1
  shift
  rm -f "$test_dir/trace.changed"
  : > "$test_dir/trace"
  : > "$test_dir/stdout"
  actual=0
  env -i PATH="$test_dir/bin:$PATH" TMPDIR="$test_dir/work" TRACE="$test_dir/trace" \
    BENCH_SIGNALS=2 BENCH_RESULTS_DIR="$test_dir/results with spaces" BENCH_OUTPUT=report.json \
    "$@" sh "$benchmark_dir/run.sh" > "$test_dir/stdout" 2>&1 || actual=$?
  [ "$actual" -eq "$expected" ] || fail "expected exit $expected, got $actual"
  [ -z "$(ls -A "$test_dir/work")" ] || fail 'temporary fixture was not removed'
}

# A source edit during either build invalidates the result before the fixture starts.
run 1 MOCK_SOURCE_CHANGE=1
contains "$test_dir/stdout" 'Checkout changed while benchmark binaries were being built'
excludes "$test_dir/trace" 'load'

# Default throughput uses one combined application, the B-tree and no history cleanup.
run 0
contains "$test_dir/trace" 'ECHO__ROLES=server,ingestion,scheduler,dispatcher,maintenance'
contains "$test_dir/trace" 'ECHO__MAINTENANCE_INTERVAL=8760h'
contains "$test_dir/trace" 'ECHO__SCHEDULER_BATCH_SIZE=256'
contains "$test_dir/trace" 'ECHO__INGESTION_BATCH_SIZE=64'
contains "$test_dir/trace" 'ECHO__INGESTION_BATCH_DELAY=2ms'
contains "$test_dir/trace" 'ECHO__INGESTION_WORKERS=2'
contains "$test_dir/trace" 'ECHO__INGESTION_QUEUE_SIZE=4096'
contains "$test_dir/trace" 'SELECT id FROM seeded;'
contains "$test_dir/trace" 'ANALYZE signals; ANALYZE signal_state; ANALYZE signal_events; ANALYZE signal_runs;'
contains "$test_dir/trace" 'docker image rm'
contains "$test_dir/trace" 'docker network rm'
contains "$test_dir/trace" 'btree'
contains "$test_dir/trace" 'mock-revision'
excludes "$test_dir/trace" 'CREATE INDEX signal_events_retention_brin'
excludes "$test_dir/stdout" '[Round'
excludes "$test_dir/trace" '--client-network'
excludes "$test_dir/trace" 'Dockerfile.client'

# The synchronous baseline remains available despite the enabled default.
run 0 BENCH_INGESTION_BATCH_SIZE=0
contains "$test_dir/trace" 'ECHO__INGESTION_BATCH_SIZE=0'

# Split roles, scheduler fixture, count retention and optional diagnostics reach the load generator.
run 0 BENCH_LAYOUT=split BENCH_REPLICAS=3 BENCH_DB_CONNECTIONS=12 BENCH_OUTAGE_SIGNALS=5 \
  BENCH_SCHEDULER_BATCH_SIZE=2 BENCH_EXPECTED_BATCH_SIZE=2 BENCH_PING_HISTORY_LIMIT=100 BENCH_HISTORY_PER_SIGNAL=20 \
  BENCH_DIAGNOSTICS=true BENCH_EXPLAIN=true BENCH_KEEP_DATABASE=true BENCH_ANALYZE_AFTER_WARMUP=true \
  BENCH_CPUS=1 BENCH_MEMORY=512m BENCH_WAL_COMPRESSION=off BENCH_MAX_WAL_SIZE=4GB BENCH_CHECKPOINT_TIMEOUT=15min \
  BENCH_INGESTION_BATCH_SIZE=32 BENCH_ROUND=2/6
contains "$test_dir/trace" 'ECHO__ROLES=ingestion'
contains "$test_dir/trace" 'ECHO__ROLES=server '
contains "$test_dir/trace" 'ECHO__ROLES=scheduler,dispatcher,maintenance'
contains "$test_dir/trace" 'ECHO__DATABASE_MAX_CONNS=4'
contains "$test_dir/trace" '--cpus 1 --memory 512m'
contains "$test_dir/trace" 'wal_compression=off -c max_wal_size=4GB -c checkpoint_timeout=15min'
contains "$test_dir/trace" 'ECHO__MAINTENANCE_INTERVAL=1m'
contains "$test_dir/trace" 'ECHO__PING_HISTORY_LIMIT=100'
contains "$test_dir/trace" 'ECHO__INGESTION_BATCH_SIZE=32'
contains "$test_dir/trace" 'ECHO__SCHEDULER_BATCH_SIZE=2'
contains "$test_dir/trace" '--scheduler-batch-size'
[ "$(grep -A1 -x -- '--scheduler-batch-size' "$test_dir/trace" | tail -n 1)" = 2 ] || fail 'scheduler batch metadata not forwarded'
contains "$test_dir/trace" 'history_per_signal=20'
contains "$test_dir/trace" "'benchmark-outage'"
contains "$test_dir/trace" 'shared_preload_libraries=pg_stat_statements,auto_explain'
contains "$test_dir/trace" '--analyze-after-warmup=true'
contains "$test_dir/trace" '--observer-metrics-url'
contains "$test_dir/trace" 'http://127.0.0.1:20081/metrics,http://127.0.0.1:30081/metrics'
contains "$test_dir/trace" '--diagnostics-interval'
contains "$test_dir/trace" '--explain-sample-rate'
contains "$test_dir/trace" 'docker network disconnect'
contains "$test_dir/stdout" '[Round 2/6] Completed: report.json'
contains "$test_dir/stdout" 'Retained benchmark database:'
[ -f "$test_dir/results with spaces/report.json.postgres.log" ] || fail 'missing saved PostgreSQL log'

# BRIN and expired history remain usable experiments and old events are seeded first.
run 0 BENCH_EVENT_AGE_INDEX=brin BENCH_EXPIRED_HISTORY_PER_SIGNAL=10 BENCH_HISTORY_PER_SIGNAL=20 BENCH_PROFILE=cpu
contains "$test_dir/trace" 'CREATE INDEX signal_events_retention_brin'
contains "$test_dir/trace" 'brin_summarize_new_values'
contains "$test_dir/trace" 'history_age_days=31'
contains "$test_dir/trace" 'history_age_days=0'
contains "$test_dir/trace" 'ECHO_COMMAND=echo-profile'
contains "$test_dir/trace" '--profile-mode'
contains "$test_dir/trace" 'http://127.0.0.1:10060'
old_line=$(grep -n 'history_age_days=31' "$test_dir/trace" | cut -d: -f1)
new_line=$(grep -n 'history_age_days=0' "$test_dir/trace" | cut -d: -f1)
[ "$old_line" -lt "$new_line" ] || fail 'expired history must precede recent history'

# Docker-native load mode forwards its network and image while retaining host-side observers.
run 0 BENCH_CLIENT_LOCATION=docker BENCH_LAYOUT=split BENCH_REPLICAS=3 BENCH_DB_CONNECTIONS=12 BENCH_DIAGNOSTICS=true
contains "$test_dir/trace" 'docker build --file test/benchmark/Dockerfile.client'
contains "$test_dir/trace" '--client-network'
contains "$test_dir/trace" '--client-image'
contains "$test_dir/trace" '--client-container'
contains "$test_dir/trace" '--observer-metrics-url'
contains "$test_dir/trace" 'track_wal_io_timing=on'
contains "$test_dir/trace" 'docker image rm echo-benchmark-client:'
contains "$test_dir/stdout" 'Load generator location: docker'
run 7 BENCH_CLIENT_LOCATION=docker MOCK_LOAD_EXIT=7
contains "$test_dir/trace" 'docker image rm echo-benchmark-client:'
contains "$test_dir/trace" 'docker rm -fv echo-benchmark.'
run 2 BENCH_CLIENT_LOCATION=invalid
contains "$test_dir/stdout" 'BENCH_CLIENT_LOCATION must be host or docker'
[ ! -s "$test_dir/trace" ] || fail 'invalid client location started fixture'

# Invalid options fail before building anything or allocating Docker resources.
run 2 BENCH_SCHEDULER_BATCH_SIZE=0
[ ! -s "$test_dir/trace" ] || fail 'invalid scheduler batch size started fixture'
run 2 BENCH_SCHEDULER_BATCH_SIZE=1025
[ ! -s "$test_dir/trace" ] || fail 'invalid scheduler batch size started fixture'
run 2 BENCH_ROUND=7/6
contains "$test_dir/stdout" 'current must not exceed total'
[ ! -s "$test_dir/trace" ] || fail 'invalid round started fixture'
run 2 BENCH_EXPIRED_HISTORY_PER_SIGNAL=10 BENCH_PING_HISTORY_LIMIT=100
contains "$test_dir/stdout" 'isolate age pruning'
[ ! -s "$test_dir/trace" ] || fail 'invalid retention started fixture'
run 2 BENCH_OUTPUT=../outside.json
[ ! -s "$test_dir/trace" ] || fail 'invalid output started fixture'
run 2 BENCH_LAYOUT=split BENCH_REPLICAS=2
[ ! -s "$test_dir/trace" ] || fail 'invalid split layout started fixture'
run 2 BENCH_WAL_COMPRESSION=invalid
[ ! -s "$test_dir/trace" ] || fail 'invalid WAL compression started fixture'
run 2 BENCH_DIAGNOSTICS=maybe
[ ! -s "$test_dir/trace" ] || fail 'invalid boolean started fixture'

# Failure preserves the original exit status and removes the database even when retention was requested.
run 7 MOCK_LOAD_EXIT=7 BENCH_KEEP_DATABASE=true BENCH_ROUND=1/2
contains "$test_dir/stdout" '[Round 1/2] Failed (exit 7)'
contains "$test_dir/trace" 'docker rm -fv'
contains "$test_dir/trace" 'docker image rm'
excludes "$test_dir/trace" 'docker network disconnect'
excludes "$test_dir/stdout" 'Completed:'

# A failed SQL seed must never launch the load generator.
run 9 MOCK_SEED_FAIL=1
if grep -x -q 'load' "$test_dir/trace"; then fail 'load launched after failed seed'; fi
contains "$test_dir/trace" 'docker network rm'

printf 'Benchmark runner tests passed\n'
