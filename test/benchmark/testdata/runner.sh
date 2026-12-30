#!/bin/sh
# Exercise the real fixture runner with mocked external commands; never start Docker.
set -eu

benchmark_dir=$(CDPATH= cd "$(dirname "$0")/.." && pwd)
harness=${1:?missing compiled benchmark harness}
temp_root=$(CDPATH= cd "${TMPDIR:-/tmp}" && pwd -P)
test_dir=$(mktemp -d "${temp_root%/}/echo-benchmark-test.XXXXXXXX")
trap 'rm -rf "$test_dir"' EXIT
trap 'exit 1' HUP INT TERM
mkdir -p "$test_dir/bin" "$test_dir/work"

# The build mock installs a load generator that records its arguments and exit status.
cat >"$test_dir/bin/go" <<'MOCK'
#!/bin/sh
set -eu
if [ "$1" = run ]; then
  [ "$2" = ./test/benchmark/cmd/runner ] && [ "$3" = compare ]
  printf '%s\n' 'benchmark compare' "$@" >> "$TRACE"
  exit 0
fi
[ "$1" = build ] && [ "$2" = -o ] && [ "$4" = ./test/benchmark/cmd/runner ]
[ "${3##*/}" = echo-benchmark ]
printf '%s\n' 'build client' >> "$TRACE"
if [ "${MOCK_SOURCE_CHANGE:-0}" = 1 ]; then touch "$TRACE.changed"; fi
if [ "${MOCK_UNTRACKED_CHANGE:-0}" = 1 ]; then printf changed > "$TRACE.untracked"; fi
cat > "$3" <<'LOAD'
#!/bin/sh
set -eu
[ "$1" = run ]
printf '%s\n' 'benchmark run' "$@" >> "$TRACE"
if [ "${MOCK_SUITE:-0}" = 1 ]; then
  while [ "$#" -gt 0 ]; do
    case "$1" in
      --ingestion-batch-size) batch=$2 ;;
      --ingestion-batch-delay) delay=${2%ms} ;;
      --ingestion-workers) workers=$2 ;;
      --ingestion-queue-size) queue=$2 ;;
      --output) output=$2 ;;
    esac
    shift
  done
  cat >"$output" <<JSON
{
  "schema_version": 1,
  "ingestion": {"size": $batch, "delay_ns": ${delay}000000, "workers": $workers, "queue_size": $queue},
  "successful": $batch, "committed": $batch, "elapsed_seconds": 1, "pings_per_second": $batch
}
JSON
fi
exit "${MOCK_LOAD_EXIT:-0}"
LOAD
chmod +x "$3"
MOCK

# The Docker mock records fixture inputs and emits the same ID/readiness shape as the real commands.
cat >"$test_dir/bin/docker" <<'MOCK'
#!/bin/sh
set -eu
printf 'docker %s\n' "$*" >> "$TRACE"
case "$1" in
  container)
    [ "$2" = inspect ] && grep -F -q -- "--name $3 " "$TRACE"
    ;;
  port)
    case "$2" in
      *-app-1) port=100 ;;
      *-app-2) port=200 ;;
      *-app-3) port=300 ;;
      *-app-4) port=400 ;;
      *-app-5) port=500 ;;
      *-app-6) port=600 ;;
      *) exit 1 ;;
    esac
    case "$3" in
      8082/tcp) printf '127.0.0.1:%s82\n' "$port" ;;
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
          count=2
          for arg in "$@"; do
            case "$arg" in signals=*) count=${arg#signals=} ;; esac
          done
          awk -v count="$count" 'BEGIN { for (i = 1; i <= count; i++) printf "00000000-0000-4000-8000-%012d\n", i }'
          ;;
      esac
    fi
    ;;
  logs) printf 'mock PostgreSQL or Echo logs\n' ;;
esac
MOCK

cat >"$test_dir/bin/curl" <<'MOCK'
#!/bin/sh
printf 'echo_worker_leader 1\n'
MOCK

# Never invoke the real credential generator or inspect the checkout's revision in a mock run.
cat >"$test_dir/bin/openssl" <<'MOCK'
#!/bin/sh
printf 'mock-benchmark-credential\n'
MOCK
cat >"$test_dir/bin/git" <<'MOCK'
#!/bin/sh
case "$1" in
  rev-parse) printf 'mock-revision\n' ;;
  diff)
    [ "${MOCK_GIT_FAIL:-0}" = 0 ] || exit 1
    if [ -e "$TRACE.changed" ]; then printf changed; fi
    ;;
  status) ;;
  ls-files)
    if [ "${MOCK_UNTRACKED_CHANGE:-0}" = 1 ]; then printf '%s\0' "$TRACE.untracked"; fi
    ;;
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

# Run a command with isolated environment defaults, including any caller BENCH_* overrides.
run_fixture() {
  expected=$1
  shift
  rm -f "$test_dir/trace.changed"
  : >"$test_dir/trace"
  printf original >"$test_dir/trace.untracked"
  : >"$test_dir/stdout"
  actual=0
  env -i PATH="$test_dir/bin:$PATH" TMPDIR="$test_dir/work" TRACE="$test_dir/trace" \
    BENCH_RUNNER="$harness" BENCH_SIGNALS=2 BENCH_RESULTS_DIR="$test_dir/results with spaces" \
    "$@" >"$test_dir/stdout" 2>&1 || actual=$?
  [ "$actual" -eq "$expected" ] || fail "expected exit $expected, got $actual"
  [ -z "$(ls -A "$test_dir/work")" ] || fail 'temporary fixture was not removed'
}

# Exercise the shell entry point directly.
run() {
  expected=$1
  shift
  run_fixture "$expected" BENCH_OUTPUT=report.json "$@" "$harness" run
}

# Check the last value of a flag forwarded to the benchmark executable.
argument() {
  actual=$(grep -A1 -x -- "$1" "$test_dir/trace" | tail -n 1)
  [ "$actual" = "$2" ] || fail "expected $1=$2, got $actual"
}

# Both Make presets use the same resource budget and distinct report paths.
run_fixture 0 make -f "$benchmark_dir/benchmark.mk" benchmark-combined
argument --duration 1m0s
argument --warmup 5s
argument --concurrency 256
argument --topology combined
argument --process-count 4
argument --database-connections 32
argument --cpus-per-process 1
argument --memory-per-process 512m
argument --output "$test_dir/results with spaces/combined.json"
argument --report detailed
argument --sql-width 100
argument --outage-signals 0
contains "$test_dir/trace" 'docker build --file test/benchmark/Dockerfile'
[ "$(grep -c 'ECHO__ROLES=server,ingestion,scheduler,dispatcher,maintenance' "$test_dir/trace")" -eq 4 ] || fail 'expected four combined processes'

run_fixture 0 make -f "$benchmark_dir/benchmark.mk" benchmark-distributed
argument --duration 1m0s
argument --warmup 5s
argument --concurrency 256
argument --topology split
argument --process-count 4
argument --database-connections 32
argument --cpus-per-process 1
argument --memory-per-process 512m
argument --output "$test_dir/results with spaces/distributed.json"
argument --report detailed
argument --sql-width 100
argument --outage-signals 0
contains "$test_dir/trace" 'docker build --file test/benchmark/Dockerfile'
[ "$(grep -c 'ECHO__ROLES=ingestion ' "$test_dir/trace")" -eq 2 ] || fail 'expected two ingestion processes'
contains "$test_dir/trace" 'ECHO__ROLES=server '
contains "$test_dir/trace" 'ECHO__ROLES=scheduler,dispatcher,maintenance'

# Both layouts run at each duration and write separate production reports.
run_fixture 0 make -f "$benchmark_dir/benchmark.mk" benchmark-performance
for layout in combined split; do
  for duration in 1m 15m; do
    contains "$test_dir/trace" "performance-$layout-$duration.json"
  done
done
argument --duration 15m0s
argument --topology split
argument --process-count 6
argument --ping-history-limit 500

# A burst starts with an empty ring and schedules each seeded signal once.
run_fixture 0 make -f "$benchmark_dir/benchmark.mk" benchmark-burst
for name in small medium large extreme; do
  contains "$test_dir/trace" "burst-$name.json"
done
contains "$test_dir/trace" '--burst=true'
argument --duration 10s
contains "$test_dir/stdout" 'Burst small (10000 signals in 1s)'
contains "$test_dir/stdout" 'Burst medium (100000 signals in 1s)'
contains "$test_dir/stdout" 'Burst large (500000 signals in 5s)'
argument --warmup 0s
argument --ping-history-limit 500
contains "$test_dir/trace" 'signals=1000000'

# The throughput preset reproduces the historical peak workload with four ingestion processes.
run_fixture 0 BENCH_SIGNALS= make -f "$benchmark_dir/benchmark.mk" benchmark-throughput
argument --duration 1m0s
argument --warmup 15s
argument --concurrency 1024
argument --topology split
argument --process-count 6
argument --database-connections 72
argument --cpus-per-process 1
argument --memory-per-process 512m
argument --postgres-image postgres:19
argument --history-per-signal 100
argument --expired-history-per-signal 0
argument --event-age-index brin
argument --ping-history-limit 0
argument --ingestion-batch-size 128
argument --ingestion-batch-delay 5ms
argument --ingestion-workers 2
argument --ingestion-queue-size 4096
argument --scheduler-batch-size 100
argument --outage-signals 0
argument --output "$test_dir/results with spaces/throughput.json"
argument --report detailed
argument --sql-width 100
contains "$test_dir/stdout" 'Seeding 100000 signals'
contains "$test_dir/trace" 'signals=100000'
contains "$test_dir/trace" 'history_per_signal=100'
contains "$test_dir/trace" 'ECHO__DATABASE_MAX_CONNS=12'
contains "$test_dir/trace" 'wal_compression=lz4 -c max_wal_size=16GB'
contains "$test_dir/trace" 'track_wal_io_timing=on'
contains "$test_dir/trace" '--analyze-after-warmup=true'
contains "$test_dir/trace" '--diagnostics-interval'
contains "$test_dir/trace" 'docker build --file test/benchmark/Dockerfile'
[ "$(grep -c 'ECHO__ROLES=ingestion ' "$test_dir/trace")" -eq 4 ] || fail 'expected four throughput ingestion processes'
[ "$(grep -c 'ECHO__ROLES=server ' "$test_dir/trace")" -eq 1 ] || fail 'expected one throughput server'
[ "$(grep -c 'ECHO__ROLES=scheduler,dispatcher,maintenance ' "$test_dir/trace")" -eq 1 ] || fail 'expected one throughput worker'
excludes "$test_dir/trace" '--profile-mode'
contains "$test_dir/trace" 'docker build --tag echo-benchmark:'
excludes "$test_dir/trace" 'test/profile/Dockerfile'
excludes "$test_dir/trace" 'auto_explain'

# Explicit overrides permit controlled variations of the same high-throughput workload.
run_fixture 0 make -f "$benchmark_dir/benchmark.mk" benchmark-throughput \
  BENCH_SIGNALS=2 BENCH_INGESTION_BATCH_SIZE=64 BENCH_INGESTION_BATCH_DELAY=2ms \
  BENCH_INGESTION_WORKERS=1 BENCH_OUTPUT=throughput-custom.json BENCH_SUMMARY=false
argument --ingestion-batch-size 64
argument --ingestion-batch-delay 2ms
argument --ingestion-workers 1
argument --output "$test_dir/results with spaces/throughput-custom.json"
argument --report detailed

# Explicit report settings take precedence over the legacy summary flag.
run 0 BENCH_SUMMARY=true BENCH_REPORT=debug BENCH_SQL_WIDTH=150
argument --report debug
argument --sql-width 150
excludes "$test_dir/trace" '--summary='

# The legacy summary flag still selects compact reporting when no mode is supplied.
run 0 BENCH_SUMMARY=true
argument --report compact

# Explicit Make overrides still work; presets cannot accidentally select the opposite layout.
run_fixture 0 BENCH_WARMUP=3s make -f "$benchmark_dir/benchmark.mk" benchmark-distributed \
  BENCH_LAYOUT=combined BENCH_REPLICAS=3 BENCH_DB_CONNECTIONS=24 BENCH_DURATION=12s \
  BENCH_CONCURRENCY=32 BENCH_CLIENT_LOCATION=host BENCH_OUTPUT=custom.json
argument --topology split
argument --process-count 3
argument --database-connections 24
argument --duration 12s
argument --warmup 3s
argument --concurrency 32
argument --output "$test_dir/results with spaces/custom.json"
excludes "$test_dir/trace" 'test/benchmark/Dockerfile'

# The existing generic targets keep their workload defaults and outage semantics.
run_fixture 0 make -f "$benchmark_dir/benchmark.mk" benchmark-ping BENCH_OUTAGE_SIGNALS=9
argument --report detailed
argument --duration 30s
argument --concurrency 64
argument --process-count 1
argument --outage-signals 0
run_fixture 0 make -f "$benchmark_dir/benchmark.mk" benchmark-scheduler
argument --outage-signals 10000
run_fixture 0 make -f "$benchmark_dir/benchmark.mk" benchmark-scheduler BENCH_OUTAGE_SIGNALS=5
argument --outage-signals 5

run_fixture 0 make -f "$benchmark_dir/benchmark.mk" benchmark-compare BASELINE=combined.json CANDIDATE=distributed.json
argument --baseline "$test_dir/results with spaces/combined.json"
argument --candidate "$test_dir/results with spaces/distributed.json"
excludes "$test_dir/trace" 'docker '

# A source edit during either build invalidates the result before the fixture starts.
run 1 MOCK_SOURCE_CHANGE=1 BENCH_EXPLAIN=true
contains "$test_dir/stdout" 'checkout changed while benchmark binaries were being built'
contains "$test_dir/stdout" 'Changed checkout component: tracked-diff'
excludes "$test_dir/trace" 'benchmark run'
excludes "$test_dir/trace" 'docker logs'
excludes "$test_dir/stdout" 'unable to collect PostgreSQL execution plans'

# Untracked content changes must also invalidate the build.
run 1 MOCK_UNTRACKED_CHANGE=1
contains "$test_dir/stdout" 'Changed checkout component: untracked-content'
excludes "$test_dir/trace" 'benchmark run'

# A failed Git snapshot cannot be accepted as a valid source fingerprint.
run 1 MOCK_GIT_FAIL=1
contains "$test_dir/stdout" 'unable to capture checkout state before building benchmark binaries'
excludes "$test_dir/trace" 'build client'
excludes "$test_dir/trace" 'docker logs'

# Default throughput uses one combined application, the B-tree and no history cleanup.
run 0
contains "$test_dir/trace" 'benchmark run'
contains "$test_dir/trace" 'ECHO__ROLES=server,ingestion,scheduler,dispatcher,maintenance'
contains "$test_dir/trace" 'ECHO__ALLOW_UNLIMITED_HISTORY=true'
contains "$test_dir/trace" 'ECHO__SCHEDULER_BATCH_SIZE=256'
contains "$test_dir/trace" 'ECHO__INGESTION_BATCH_SIZE=64'
contains "$test_dir/trace" 'ECHO__INGESTION_BATCH_DELAY=2ms'
contains "$test_dir/trace" 'ECHO__INGESTION_WORKERS=2'
contains "$test_dir/trace" 'ECHO__INGESTION_QUEUE_SIZE=4096'
contains "$test_dir/trace" 'SELECT id FROM seeded;'
contains "$test_dir/trace" 'ANALYZE signals;'
contains "$test_dir/trace" 'ANALYZE signal_state;'
contains "$test_dir/trace" 'ANALYZE signal_events;'
contains "$test_dir/trace" 'ANALYZE signal_runs;'
contains "$test_dir/trace" 'docker image rm'
contains "$test_dir/trace" 'docker network rm'
contains "$test_dir/trace" 'brin'
contains "$test_dir/trace" 'mock-revision'
excludes "$test_dir/trace" 'CREATE INDEX signal_events_retention ON'
excludes "$test_dir/stdout" '[Round'
excludes "$test_dir/trace" '--client-network'
excludes "$test_dir/trace" 'test/benchmark/Dockerfile'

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
contains "$test_dir/trace" 'ECHO__ALLOW_UNLIMITED_HISTORY=true'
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
contains "$test_dir/stdout" '[Round 2/6] Running: report.json'
excludes "$test_dir/stdout" 'Completed:'
contains "$test_dir/stdout" 'Retained benchmark database:'
[ -f "$test_dir/results with spaces/report.json.postgres.log" ] || fail 'missing saved PostgreSQL log'

# The legacy index replaces BRIN before expired and recent seeding.
run 0 BENCH_EVENT_AGE_INDEX=btree BENCH_EXPIRED_HISTORY_PER_SIGNAL=10 BENCH_HISTORY_PER_SIGNAL=20 BENCH_PROFILE=cpu
contains "$test_dir/trace" 'CREATE INDEX signal_events_retention ON'
excludes "$test_dir/trace" 'brin_summarize_new_values'
contains "$test_dir/trace" 'history_age_days=31'
contains "$test_dir/trace" 'history_age_days=0'
contains "$test_dir/trace" 'docker build --file test/profile/Dockerfile --tag echo-benchmark:'
contains "$test_dir/trace" "ECHO_PROFILE__LISTEN_ADDRESS=0.0.0.0:6060"
contains "$test_dir/trace" "ECHO_PROFILE__MODE=cpu"
contains "$test_dir/trace" "ECHO_PROFILE__TOKEN=mock-benchmark-credential"
excludes "$test_dir/trace" 'docker build --tag echo-benchmark:'
excludes "$test_dir/trace" 'ECHO_COMMAND='
contains "$test_dir/trace" '--profile-mode'
contains "$test_dir/trace" 'http://127.0.0.1:10060'
old_line=$(grep -n 'history_age_days=31' "$test_dir/trace" | cut -d: -f1)
new_line=$(grep -n 'history_age_days=0' "$test_dir/trace" | cut -d: -f1)
[ "$old_line" -lt "$new_line" ] || fail 'expired history must precede recent history'

# Production ring uses the migrated schema and the configured shared limit.
run 0 BENCH_HISTORY_PER_SIGNAL=100 BENCH_PING_HISTORY_LIMIT=500
contains "$test_dir/trace" 'ECHO__PING_HISTORY_LIMIT=500'
contains "$test_dir/trace" 'INSERT INTO signal_pings'
argument --ping-history-limit 500

# Scattered runs use one mixed insert and carry the layout into report metadata.
run 0 BENCH_SCATTER_HISTORY=true BENCH_EXPIRED_HISTORY_PER_SIGNAL=10 BENCH_HISTORY_PER_SIGNAL=90
contains "$test_dir/trace" 'expired=10'
contains "$test_dir/trace" 'total=100'
contains "$test_dir/trace" '--scatter-history=true'
excludes "$test_dir/trace" 'history_age_days='
run 1 BENCH_SCATTER_HISTORY=true BENCH_HISTORY_PER_SIGNAL=90
run 1 BENCH_SCATTER_HISTORY=true BENCH_EXPIRED_HISTORY_PER_SIGNAL=10

# Docker-native load mode forwards its network and image while retaining host-side observers.
run 0 BENCH_CLIENT_LOCATION=docker BENCH_LAYOUT=split BENCH_REPLICAS=3 BENCH_DB_CONNECTIONS=12 BENCH_DIAGNOSTICS=true
contains "$test_dir/trace" 'docker build --file test/benchmark/Dockerfile'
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
run 1 BENCH_CLIENT_LOCATION=invalid
contains "$test_dir/stdout" 'BENCH_CLIENT_LOCATION'
[ ! -s "$test_dir/trace" ] || fail 'invalid client location started fixture'

# Invalid options fail before building anything or allocating Docker resources.
run 1 BENCH_SCHEDULER_BATCH_SIZE=0
[ ! -s "$test_dir/trace" ] || fail 'invalid scheduler batch size started fixture'
run 1 BENCH_SCHEDULER_BATCH_SIZE=1025
[ ! -s "$test_dir/trace" ] || fail 'invalid scheduler batch size started fixture'
run 1 BENCH_ROUND=7/6
contains "$test_dir/stdout" 'current must not exceed total'
[ ! -s "$test_dir/trace" ] || fail 'invalid round started fixture'
run 1 BENCH_EXPIRED_HISTORY_PER_SIGNAL=10 BENCH_PING_HISTORY_LIMIT=100
contains "$test_dir/stdout" 'isolate age pruning'
[ ! -s "$test_dir/trace" ] || fail 'invalid retention started fixture'
run 1 BENCH_OUTPUT=../outside.json
run 1 BENCH_SUMMARY=invalid
[ ! -s "$test_dir/trace" ] || fail 'invalid output started fixture'
run 1 BENCH_LAYOUT=split BENCH_REPLICAS=2
[ ! -s "$test_dir/trace" ] || fail 'invalid split layout started fixture'
run 1 BENCH_WAL_COMPRESSION=invalid
[ ! -s "$test_dir/trace" ] || fail 'invalid WAL compression started fixture'
run 1 BENCH_DIAGNOSTICS=maybe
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
if grep -x -q 'benchmark run' "$test_dir/trace"; then fail 'load launched after failed seed'; fi
contains "$test_dir/trace" 'docker network rm'

# Exercise Make, tinyflags, isolated fixture rounds and report replay together.
run_fixture 0 MOCK_SUITE=1 make -f "$benchmark_dir/benchmark.mk" benchmark-ingestion
contains "$test_dir/stdout" '[Round 6/6]'
contains "$test_dir/stdout" 'Highest median'
argument --database-connections 72
argument --ingestion-workers 1
argument --topology split
suite_dir=$(find "$test_dir/results with spaces" -type d -name 'ingestion-*' | head -n 1)
[ -f "$suite_dir/rounds.txt" ] || fail 'missing suite plan'

run_fixture 0 make -f "$benchmark_dir/benchmark.mk" benchmark-summary BENCH_RESULTS_DIR="$suite_dir"
contains "$test_dir/stdout" 'Highest median'
[ ! -s "$test_dir/trace" ] || fail 'report replay launched a fixture'

printf 'Benchmark runner tests passed\n'


