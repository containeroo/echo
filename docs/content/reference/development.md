# Development

The binary is named `echo`; use `./echo` (or its absolute path) to avoid invoking the shell’s built-in `echo` command.

```sh
make test
make frontend
go run ./cmd/echo --help
```

Set `ECHO_TEST_DATABASE_URL` to exercise the PostgreSQL integration tests. CI supplies a disposable PostgreSQL instance.

## Common targets

```sh copy=false
make run              # Start PostgreSQL and Echo on assigned local ports
make run-distributed  # Start five role containers and open Echo
make test             # Go tests and TypeScript checks
make check            # Unit tests, frontend checks and linting
make check-all        # All checks, PostgreSQL reliability and browser tests
make test-reliability # Race-enabled tests with disposable PostgreSQL
make lint             # Go lint and frontend type checking
make fmt              # Format Go and frontend source
make build            # Build the embedded application binary
```

`make run` uses the shared `deploy/docker-compose.yaml`, starts only the `echo-db` service, and runs Echo from source on the host. The Makefile supplies development-only credentials and dynamically assigned loopback ports. Compose requires the application credentials during configuration interpolation even when starting only PostgreSQL; the Makefile supplies them using the same persisted encryption key as the local Go process. `make postgres` starts just the database; `make serve` runs Echo against the already running database.

`make run` and `make serve` enable the status role by default. Use **Sharing** on a signal as a group manager to publish its status page and badges. Signals stay private until published. `make ports` prints the status origin. Override the local port with `ECHO_STATUS_ASSIGNED_PORT` or the advertised address with `STATUS_PUBLIC_URL`.

The development database persists in the `echo-db` named volume when the Compose project name is unchanged. Do not remove the volume or `.dev-receiver-key`. The standalone deployment uses the published image and requires explicit credentials; see [Deployment](../administration/deployment.md#docker-compose).

The current `go.mod` specifies Go 1.27. Node.js 24 or later and npm are required to build from source. Use the version required by your checkout. Local development persists its receiver encryption key in `.dev-receiver-key`; do not commit that file.

## Distributed local development

Run the current source in five dedicated Echo containers with Docker Compose:

```sh
make run-distributed
```

The target builds a single local image, starts the five role containers in the foreground alongside the existing background PostgreSQL service, and opens the browser when the server's `/readyz` endpoint responds. Docker Compose streams the logs of all five roles to the terminal with service name prefixes. Use `make serve-distributed` to run without opening the browser. Press Ctrl+C to gracefully stop the five Echo containers; PostgreSQL remains running and its named volume is preserved. If a role container exits, Compose stops the remaining Echo roles. Re-run the startup target after source changes to rebuild the image. The role containers share the same image, development database, named volume and receiver encryption key as the local development workflow (the host-based `make run` builds a separate host binary).

| Container          | Role          | Responsibility                                                                |
| ------------------ | ------------- | ----------------------------------------------------------------------------- |
| `echo-server`      | `server`      | Browser UI, REST API, declarative resource configuration and system dashboard |
| `echo-ingestion`   | `ingestion`   | Ping and execution-report HTTP endpoints                                      |
| `echo-scheduler`   | `scheduler`   | Schedule, execution and pause deadlines                                       |
| `echo-dispatcher`  | `dispatcher`  | Notification delivery and retries                                             |
| `echo-maintenance` | `maintenance` | Retention and housekeeping                                                    |
| `echo-db`          | PostgreSQL    | Shared durable database                                                       |

The application, ingestion, server management and PostgreSQL ports use the existing dynamically assigned loopback bindings. All Echo containers use the assigned management port internally as well, allowing the default seeded loopback webhook to reach the dispatcher's own health endpoint. The other four management listeners are reachable only on the Compose network. Open **Administration → System** and refresh to inspect all five Echo roles through Compose DNS. `make seed` works against the same database in either layout.

The distributed overlay is `deploy/docker-compose.distributed.yaml`; the regular deployment example remains unchanged. It enables debug, access logging, metrics and the system dashboard, and mounts `deploy/configuration/` read-only into the server container. Host-only `RUN_ARGS` are not applied to these containers. Stop the host Echo process before starting the distributed stack; press Ctrl+C before returning to `make run`. Do not run the published-image Compose `echo` service on the same assigned ports. Stopping the distributed roles does not delete the database or its volume. The local layout has one instance of each role, rather than the benchmark's four ingestion containers and combined background worker. The browser launch waits for server readiness only; inspect the system dashboard or foreground role logs for worker startup failures.

## Reliability tests

Run the race-enabled application, authentication, signal, notification and PostgreSQL suites:

```sh
make test-reliability
```

Docker must be running. The target starts a uniquely named PostgreSQL 19 container on a Docker-assigned loopback port, waits for the database to accept TCP connections, and removes the container and its anonymous volume on completion, including test failures and ordinary interruptions. The runner does not use the development database or volume; the application tests start disposable Echo subprocesses themselves. The Go race detector requires CGO and a C compiler.

To reuse an explicitly supplied disposable database instead, set its connection URL:

```sh
ECHO_TEST_DATABASE_URL='postgres://postgres:test@127.0.0.1:5432/postgres?sslmode=disable' \
  make test-reliability
```

With a nonempty `ECHO_TEST_DATABASE_URL`, the target does not invoke Docker or manage the supplied database. The tests create and drop isolated schemas. CI uses this override with its PostgreSQL service. Never point the tests at a production database. Coverage includes delivery contention, ordering across shared receivers, lease expiry and fencing, interrupted sends, cancellation during network I/O, concurrent reports and leader election. Deterministic HTTP fixtures simulate slow and fast destinations without relying on an external network service.

The distributed-role test in `internal/app/run_test.go` starts one independent subprocess per runtime role plus a combined replica sharing one isolated schema, checks HTTP route isolation and durable ingestion, then verifies scheduler failover and graceful shutdown. The worker recovery test starts the Go test binary as a separate process running the production worker loop against the same isolated schema, kills it after a local webhook receives its request, and verifies that a successor recovers the abandoned delivery, retries a rejected response and sends the queued restoration in order. The test shortens the persisted lease deadline and retry delay to keep the suite fast; it does not replace the worker timers with sleeps. Another worker test exercises runtime expiration, late completion and recovery through real webhook delivery. The suite also loads successive YAML configurations while execution progress is being reported and checks that existing runs retain their original limits. Mutation tests verify that pauses, signal transfers and deletion invalidate outstanding claims, and that subsequent retry attempts use updated receiver settings.

For an optional signed webhook interoperability test, use [Hookglass](https://github.com/gi8lino/hookglass) with support for the `{method}` and `{request-target}` HMAC placeholders. Echo provides the matching configuration in `test/hookglass.yaml`.

From the Echo checkout, generate a disposable signing key and print the configuration path:

```sh
export WEBHOOK_SECRET="$(openssl rand -hex 32)"
printf '%s\n' "$(pwd)/test/hookglass.yaml"
```

Start Hookglass in its checkout in another terminal. Set `WEBHOOK_SECRET` there to the same disposable key and replace the configuration path with the printed absolute path:

```sh
make run HOOKGLASS_ASSIGNED_PORT=8080 CONFIG=/absolute/path/to/echo/test/hookglass.yaml
```

Back in the Echo checkout, run the reliability suite with Hookglass enabled:

```sh
ECHO_TEST_HOOKGLASS_URL='http://127.0.0.1:8080/hmac?channel=ops%2Ftest&source=echo' \
  ECHO_TEST_HOOKGLASS_SIGNING_KEY="$WEBHOOK_SECRET" \
  make test-reliability
```

The test first requires HTTP 401 for an unsigned request. It then sends signed Missing and Restored notifications through the actual PostgreSQL queue and sender, checks that both deliveries succeed and verifies that no pending delivery remains eligible. Hookglass verifies the timestamp, method, escaped request target (including query) and raw body, and should log two accepted synthetic payloads. Use only a local development instance and disposable credentials; Hookglass's `/echo` endpoint remains unauthenticated. Deterministic signing and failure tests remain part of the ordinary suite.

## Ping throughput benchmark

Run `make benchmark-ping` with Docker, Go, curl and OpenSSL installed. It builds the current Echo source, starts a fresh PostgreSQL container and one or more Echo containers on a private Docker network, seeds healthy interval signals with no receivers, and sends ordinary unauthenticated `POST /ping/{uuid}` requests through the real HTTP listener. It uses the normal scheduler, metrics, transactions and PostgreSQL durability settings; debug and access logging are disabled. The development database and credentials are not used. Containers, anonymous volumes, the temporary image tag and network are removed after completion or ordinary interruption.

```sh
make benchmark-ping
make benchmark-ping \
  BENCH_SIGNALS=100000 \
  BENCH_CONCURRENCY=64 \
  BENCH_DURATION=60s
```

```sh
make benchmark-ping \
  BENCH_SIGNALS=1000000 \
  BENCH_CONCURRENCY=128 \
  BENCH_DURATION=60s
```

### One-minute deployment benchmarks

Run the two presets to measure combined and distributed roles with the same default budget:

```sh
make benchmark-combined
make benchmark-distributed
make benchmark-compare BASELINE=combined.json CANDIDATE=distributed.json
```

Both presets use a 60-second measurement after a 5-second warmup, four Echo processes, 256 concurrent clients, 10,000 signals, 32 total application database connections, Docker-native load generation, and per-process limits of one CPU and 512 MiB. The combined preset runs every role in all four processes; the distributed preset uses the existing `split` layout (two ingestion processes, one server and one scheduler/dispatcher/maintenance process). They print a compact summary of throughput, latency, verification, CPU and memory and save verified reports as `combined.json` and `distributed.json` in `BENCH_RESULTS_DIR`. Successful reruns replace those reports; use `BENCH_OUTPUT` to keep separate results. The workload and resource defaults can be overridden with the existing `BENCH_*` variables; keep them identical for a controlled comparison. Setup, warmup, draining and cleanup are outside the one-minute admission window.

### High-throughput benchmark

```sh
make benchmark-throughput
```

The default split deployment runs four ingestion processes, one server and one process for scheduling, dispatch and maintenance. Each gets one CPU, 512 MiB of memory and 12 database connections. See [Benchmark topology](performance.md#benchmark-topology) for the container layout.

The Docker client runs 1,024 concurrent workers against 100,000 signals. Setup seeds 100 pings per signal (10 million rows). After a 15-second warmup, the runner refreshes PostgreSQL statistics and measures traffic for 60 seconds.

Each ingestion process uses two workers, a queue of 4,096 and batches of up to 128 pings with a 5 ms delay. The scheduler processes up to 100 signals per batch. PostgreSQL 19 uses LZ4 WAL compression, a 16 GB maximum WAL size and a BRIN index on event age. Count-based ping retention, profiling and query plan sampling are off by default.

The runner prints a summary and saves diagnostics in `test/benchmark/results/throughput.json`. Set `BENCH_OUTPUT` to keep separate runs, `BENCH_RESULTS_DIR` to change the directory or `BENCH_SUMMARY=false` for detailed console output.

At revision `ffe490e`, three runs produced a median of 95,653 committed pings/sec. That profile used a B-tree index on event age. Run `make benchmark-ingestion BENCH_REPEATS=3` for the [six-profile comparison](performance.md#compare-ingestion-configurations).

### Burst benchmark

Run `make benchmark-burst` to send one ordinary ping per signal. Each run starts with a fresh PostgreSQL database, an empty ping history with a limit of 500 per signal, and no warmup. The default deployment uses four ingestion replicas and 1,024 concurrent clients.

| Scenario |   Signals | Window | Target pings/sec |
| -------- | --------: | -----: | ---------------: |
| Small    |    10,000 |    1 s |           10,000 |
| Medium   |   100,000 |    1 s |          100,000 |
| Large    |   500,000 |    5 s |          100,000 |
| Extreme  | 1,000,000 |   10 s |          100,000 |

The client spaces requests evenly across the window. When all workers are busy, pending requests wait for a free worker, even past the deadline. Check how many started and received acknowledgements within the window before interpreting throughput. Drain time includes late starts. The tail starts at the last dispatch and ends at the final response. Latency percentiles exclude time waiting for a client worker.

Queue wait and rejected pings indicate ingestion pressure. After drain, the runner times how long it takes to confirm readiness on all ingestion replicas. Short runs may finish before Docker reports a CPU sample.

Each verified run writes `burst-<scenario>.json` in `test/benchmark/results/`. Verification requires one committed ping per signal, matching HTTP acknowledgements and no unexpected Missing events. The seeded signals have long deadlines, so this check does not exercise pings racing a deadline. A failed run stops the suite and leaves any previous verified report in place.

### README performance runs

Run `make benchmark-performance` to measure one combined process and six split processes (four ingestion replicas) for one minute and 15 minutes each. The four runs take 32 minutes plus setup, warmup and cleanup. Each starts with a fresh database, 100,000 signals, 100 pings per signal and a limit of 500. The load generator uses 1,024 clients and the application shares 72 database connections. Each Echo process gets one CPU and 512 MiB, so the split deployment has a larger total CPU and memory budget.

Use `pings_per_second` and `latency_ms.p99` from the four verified JSON reports in `test/benchmark/results/`. The names follow `performance-<layout>-<duration>.json`, where the layout is `combined` or `split` and the duration is `1m` or `15m`. Rerunning the target replaces those files. The earlier [prototype results](performance.md#ping-history-benchmarks) used a different writer.

### Example results

The combined result is a single local ARM64 run. The split result shows median throughput and median p99 across three local ARM64 runs. Both measured ordinary unauthenticated pings with batching. Both used PostgreSQL 19, 15 seconds of warmup, a 60-second measurement, 100 seeded history events per signal, post-warmup analysis and diagnostics. Echo processes were limited to one CPU and 512 MiB each. All runs disabled ping count retention and recorded zero failed requests.

| Layout                                                             | Result                            | Workload and settings                                                                                                                                                                                                     |
| ------------------------------------------------------------------ | --------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| One combined process                                               | About 25,300 pings/sec; p99 23 ms | 10,000 signals, 128 clients, host load generator, 12 database connections, batch size 32 with 4 workers and a 2ms collection delay, WAL compression off and 4 GB maximum WAL size. Revision `b43d92a`.                    |
| Split: four ingestion processes, one server and one worker process | 95,653 pings/sec; p99 27 ms       | 100,000 signals, 1,024 clients, Docker load generator, 72 total database connections, batch size 128, 5ms collection delay and 2 workers per process, LZ4 WAL compression and 16 GB maximum WAL size. Revision `ffe490e`. |

The different revisions, client locations, signal populations, concurrency and database settings mean these numbers **do not measure the benefit of splitting roles**. The shared PostgreSQL container and load generator also consume resources beyond the Echo process limits. Results depend on hardware, workload and database settings; a short run does not establish sustained capacity.

To run similar workloads on the current checkout, with fresh disposable databases:

```sh
make benchmark-ping \
  BENCH_LAYOUT=combined \
  BENCH_REPLICAS=1 \
  BENCH_DB_CONNECTIONS=12 \
  BENCH_CLIENT_LOCATION=host \
  BENCH_CPUS=1 \
  BENCH_MEMORY=512m \
  BENCH_SIGNALS=10000 \
  BENCH_CONCURRENCY=128 \
  BENCH_HISTORY_PER_SIGNAL=100 \
  BENCH_WARMUP=15s \
  BENCH_DURATION=60s \
  BENCH_ANALYZE_AFTER_WARMUP=true \
  BENCH_DIAGNOSTICS=true \
  BENCH_WAL_COMPRESSION=off \
  BENCH_MAX_WAL_SIZE=4GB \
  BENCH_INGESTION_BATCH_SIZE=32 \
  BENCH_INGESTION_BATCH_DELAY=2ms \
  BENCH_INGESTION_WORKERS=4 \
  BENCH_OUTPUT=example-combined.json
```

For the split example, use `make benchmark-throughput` as described in [High-throughput benchmark](#high-throughput-benchmark). These commands may produce different results and require substantial disposable database storage.

See [Benchmark methodology](performance.md#benchmark-methodology) for the measurement boundaries, acknowledgement and database verification contract, and latency interpretation. [Performance](performance.md) also documents the historical environment, ingestion delay and scheduler batch-size comparisons, charts, CPU and storage efficiency, and the reasoning behind the application defaults. The scheduler comparison used the same split layout and revision, but a 180-second measurement with 512 concurrent clients, 100,000 healthy signals and another 100,000 overdue signals.

To repeat the scheduler comparison on the current checkout:

```sh
for batch in 100 256 512 1024; do
  make benchmark-scheduler \
    BENCH_LAYOUT=split \
    BENCH_REPLICAS=6 \
    BENCH_DB_CONNECTIONS=72 \
    BENCH_CLIENT_LOCATION=docker \
    BENCH_CPUS=1 \
    BENCH_MEMORY=512m \
    BENCH_SIGNALS=100000 \
    BENCH_OUTAGE_SIGNALS=100000 \
    BENCH_CONCURRENCY=512 \
    BENCH_HISTORY_PER_SIGNAL=100 \
    BENCH_WARMUP=15s \
    BENCH_DURATION=180s \
    BENCH_ANALYZE_AFTER_WARMUP=true \
    BENCH_DIAGNOSTICS=true \
    BENCH_WAL_COMPRESSION=lz4 \
    BENCH_MAX_WAL_SIZE=16GB \
    BENCH_INGESTION_BATCH_SIZE=64 \
    BENCH_INGESTION_BATCH_DELAY=2ms \
    BENCH_INGESTION_WORKERS=2 \
    BENCH_SCHEDULER_BATCH_SIZE="$batch" \
    BENCH_EXPECTED_BATCH_SIZE="$batch" \
    BENCH_OUTPUT="scheduler-batch-${batch}.json" || exit 1
done
```

For a controlled layout comparison, keep workload and resources aligned as described below and repeat the runs.

### Compare one and two Echo replicas

`BENCH_REPLICAS` defaults to one. All replicas share a disposable PostgreSQL instance. `BENCH_DB_CONNECTIONS` is the total application pool budget and must divide evenly across replicas, with at least four connections per replica. Each client worker rotates through the application listeners and chooses a signal independently. The report verifies each listener's acknowledgements against its committed ping counter and checks the combined total against the change in retained ordinary ping events plus the cumulative count removed by maintenance in PostgreSQL. Database counts run outside the timed load window.

```sh
for concurrency in 32 64 128; do
  for replicas in 1 2; do
    make benchmark-ping \
      BENCH_REPLICAS="$replicas" \
      BENCH_DB_CONNECTIONS=32 \
      BENCH_SIGNALS=1000000 \
      BENCH_CONCURRENCY="$concurrency" \
      BENCH_WARMUP=30s \
      BENCH_DURATION=180s \
      BENCH_WAL_COMPRESSION=lz4 \
      BENCH_MAX_WAL_SIZE=4GB \
      BENCH_OUTPUT="ping-r${replicas}-c${concurrency}.json" || exit 1
  done
  make benchmark-compare \
    BASELINE="ping-r1-c${concurrency}.json" \
    CANDIDATE="ping-r2-c${concurrency}.json" || exit 1
done
```

Keep Docker's CPU and memory allocation fixed. Compare committed throughput and p99 at equal concurrency, then repeat the most promising pair three times with distinct output names and alternate the run order. JSON `replica_acknowledgements` follows listener order. The `echo` resource entry covers the whole application, and multi-replica runs also expose each container separately. PostgreSQL resource and storage measurements cover the shared database once.

To isolate contention between the scheduler and an in-flight ping, run `go test -v ./internal/postgres -run '^TestSchedulerDuringInFlightPing$' -count=1` with `ECHO_TEST_DATABASE_URL` pointing at a test database. It holds a ping immediately before commit, observes whether other deadlines have committed while the scheduler waits, then releases the ping and checks the unrelated signals.

| Variable                      | Default                      | Purpose                                                              |
| ----------------------------- | ---------------------------- | -------------------------------------------------------------------- |
| `BENCH_SIGNALS`               | `10000`                      | Number of healthy signals, 1–1000000                                 |
| `BENCH_CLIENT_LOCATION`       | `host`                       | HTTP load generator location: `host` or `docker`                     |
| `BENCH_CONCURRENCY`           | `64`                         | Concurrent HTTP clients, 1–4096                                      |
| `BENCH_REPLICAS`              | `1`                          | Total Echo processes, 1–16                                           |
| `BENCH_LAYOUT`                | `combined`                   | `combined` or `split` runtime-role layout                            |
| `BENCH_CPUS`                  | Empty                        | Docker CPU limit per Echo process                                    |
| `BENCH_MEMORY`                | Empty                        | Docker memory limit per Echo process                                 |
| `BENCH_DURATION`              | `30s`                        | Measured admission window, Go duration                               |
| `BENCH_WARMUP`                | `5s`                         | Unmeasured warmup, Go duration (0s disables)                         |
| `BENCH_DB_CONNECTIONS`        | `32`                         | Echo database pool limit, 4–90                                       |
| `BENCH_POSTGRES_IMAGE`        | `postgres:19`                | PostgreSQL image used for the disposable database                    |
| `BENCH_WAL_COMPRESSION`       | Empty (server default)       | `off`, `on`, `pglz`, `lz4` or `zstd` (if supported by the image)     |
| `BENCH_MAX_WAL_SIZE`          | Empty (server default)       | PostgreSQL `max_wal_size`, e.g. `4GB`                                |
| `BENCH_CHECKPOINT_TIMEOUT`    | Empty (server default)       | PostgreSQL `checkpoint_timeout`, e.g. `15min`                        |
| `BENCH_DIAGNOSTICS`           | `false`                      | Enable extended PostgreSQL diagnostics (disposable fixture only)     |
| `BENCH_DIAGNOSTICS_INTERVAL`  | `1s`                         | Backend activity sample interval, 1s–1m                              |
| `BENCH_INGESTION_BATCH_SIZE`  | `64`                         | Maximum ordinary pings per batch; 0 disables batching                |
| `BENCH_INGESTION_BATCH_DELAY` | `2ms`                        | Maximum collection delay after the first request                     |
| `BENCH_INGESTION_WORKERS`     | `2`                          | Concurrent batches per ingestion process                             |
| `BENCH_INGESTION_QUEUE_SIZE`  | `4096`                       | Waiting request capacity per ingestion process                       |
| `BENCH_SCHEDULER_BATCH_SIZE`  | `256`                        | Maximum signals per scheduler transaction                            |
| `BENCH_RESULTS_DIR`           | `test/benchmark/results`     | Directory for local JSON reports                                     |
| `BENCH_SUMMARY`               | `false` (`true` for presets) | Compact console output; JSON diagnostics are unchanged               |
| `BENCH_OUTPUT`                | Generated unique name        | JSON report filename (written only after verification succeeds)      |
| `BENCH_ROUND`                 | Empty                        | Optional suite progress label, e.g. `1/6` (current/total, 1–1000000) |

The benchmark uses one Tinyflags measurement command tree. Run `go run ./test/benchmark/cmd/runner --help` to inspect its commands. The private `load` subcommand serves the persistent JSON worker protocol inside Docker. The native Go orchestration command in `test/benchmark/cmd/harness` validates configuration, provisions the stack, prepares SQL fixtures, runs measurements and cleans up. Makefile presets remain in `test/benchmark/benchmark.mk`; comparisons use the same verified JSON report schema. Run `make test-benchmark-runner` to execute the mocked external-command regression suite against the Go orchestrator without Docker. High-volume SQL fixtures remain separate from the UI examples. Both benchmark executables share `test/benchmark/internal`: the harness owns environment orchestration, the runner owns workload execution, and the common packages own configuration, CLI registration, SQL fixtures, source verification, stack lifecycle and reporting. The mocked runner regression script lives in `test/benchmark/testdata/runner.sh`.

### Compare combined and split roles

Use the same process count, per-process Docker limits, database pool budget and workload for both runs. In `combined` mode every process runs all roles. `split` requires at least three processes: the first processes run ingestion, the penultimate process runs server, and the last runs scheduler, dispatcher and maintenance. The benchmark drives only ingestion listeners, but scrapes diagnostics and samples resources for every process. It rejects a run if a non-ingestion observer records committed pings. Pool limits are divided equally among all Echo processes; dedicated PostgreSQL listener connections are additional and differ by layout.

```sh
make benchmark-ping \
  BENCH_LAYOUT=combined \
  BENCH_REPLICAS=3 \
  BENCH_DB_CONNECTIONS=24 \
  BENCH_CPUS=1 \
  BENCH_MEMORY=512m \
  BENCH_OUTPUT=roles-combined.json
```

```sh
make benchmark-ping \
  BENCH_LAYOUT=split \
  BENCH_REPLICAS=3 \
  BENCH_DB_CONNECTIONS=24 \
  BENCH_CPUS=1 \
  BENCH_MEMORY=512m \
  BENCH_OUTPUT=roles-split.json
```

```sh
make benchmark-compare \
  BASELINE=roles-combined.json \
  CANDIDATE=roles-split.json
```

The report records the layout, process count, per-process limits and total application pool budget. The comparison warns when those budgets differ or are unspecified; it cannot verify Docker host limits, physical hardware or the additional database listener connections. Repeat runs and inspect PostgreSQL utilization before drawing conclusions.

The fixed-total-budget comparison above allocates three ingestion-capable processes in combined mode but only one in split mode. To compare at equal ingestion replica counts, CPU limits and configured pool limits per ingestion process, use the following pairs instead. Split mode reserves two additional processes for server and background roles, so these comparisons deliberately use different total resource budgets. Each process receives eight pool connections; dedicated PostgreSQL listener connections are not included in that budget.

```sh
make benchmark-ping \
  BENCH_LAYOUT=combined \
  BENCH_REPLICAS=1 \
  BENCH_DB_CONNECTIONS=8 \
  BENCH_CPUS=1 \
  BENCH_MEMORY=512m \
  BENCH_OUTPUT=combined-single.json
```

```sh
make benchmark-ping \
  BENCH_LAYOUT=split \
  BENCH_REPLICAS=3 \
  BENCH_DB_CONNECTIONS=24 \
  BENCH_CPUS=1 \
  BENCH_MEMORY=512m \
  BENCH_OUTPUT=split-single.json
```

```sh
make benchmark-ping \
  BENCH_LAYOUT=combined \
  BENCH_REPLICAS=3 \
  BENCH_DB_CONNECTIONS=24 \
  BENCH_CPUS=1 \
  BENCH_MEMORY=512m \
  BENCH_OUTPUT=combined-triple.json
```

```sh
make benchmark-ping \
  BENCH_LAYOUT=split \
  BENCH_REPLICAS=5 \
  BENCH_DB_CONNECTIONS=40 \
  BENCH_CPUS=1 \
  BENCH_MEMORY=512m \
  BENCH_OUTPUT=split-triple.json
```

```sh
make benchmark-compare \
  BASELINE=combined-single.json \
  CANDIDATE=split-single.json
```

```sh
make benchmark-compare \
  BASELINE=combined-triple.json \
  CANDIDATE=split-triple.json
```

Keep the signal count, outage count, duration, warmup, seeded history and PostgreSQL image identical within each comparison. Differences in concurrency, load-generator platform or location, and configured database connection budgets are reported as warnings to support intentional scaling experiments. Existing verified JSON reports remain compatible; reports without client location metadata are treated as host runs.

The Go load generator reuses HTTP connections, selects seeded permanent UUIDs uniformly with a fixed pseudorandom seed, stops admitting requests at the phase deadline and drains outstanding requests. It measures successful pings per second using the full measured elapsed time, including drain, and reports p50/p95/p99 successful-response latency (rounded up to milliseconds), error counts and the equivalent daily rate. It checks the increase in `echo_signal_reports_total{kind="ping"}` against the measured HTTP acknowledgements and fails on any request error, missing metrics, or mismatch. The counter is sampled outside the measured interval. Database growth and WAL generation now exclude warmup but include background work and the boundary scrapes. They are reported in bytes and bytes per successful ping. Pool acquisition and scheduler counters are sampled at the boundaries; the differences include the diagnostic queries themselves. Docker statistics are sampled approximately every two seconds during the measured run, reporting mean sampled CPU percentage and peak sampled CPU and memory, not exact peaks or CPU-time integrals. Very short runs may finish before a sample is available. Seeding, image build and startup are excluded from throughput.

This is a closed-loop saturation test, not a fixed-arrival-rate or long-term retention test. Compare runs at different concurrency and signal counts with identical Docker CPU/memory limits, PostgreSQL version, pool size and duration. By default the load generator runs on the host and competes with the Docker VM for CPU; Docker mode places it inside the VM instead. Large populations and prolonged runs consume disk space; begin with the defaults. Daily rate is an extrapolation, not proof that the service can sustain that load for 24 hours. Notification delivery, authenticated pings, correlated execution reports, retention cleanup and multi-replica performance require separate workloads.

### Compare revisions

```sh
make benchmark-ping \
  BENCH_SIGNALS=100000 \
  BENCH_CONCURRENCY=32 \
  BENCH_DURATION=60s \
  BENCH_OUTPUT=baseline.json
```

Repeat with the same workload after changing Echo.

```sh
make benchmark-ping \
  BENCH_SIGNALS=100000 \
  BENCH_CONCURRENCY=32 \
  BENCH_DURATION=60s \
  BENCH_OUTPUT=optimized.json
```

```sh
make benchmark-compare \
  BASELINE=baseline.json \
  CANDIDATE=optimized.json
```

Each successful run saves a JSON report in `test/benchmark/results/` by default, using a unique filename unless `BENCH_OUTPUT` names one. The comparison target looks for both filenames in the same directory. Set `BENCH_RESULTS_DIR` on benchmark and comparison commands to use another directory. Reports are ignored by Git. A successful run using an existing `BENCH_OUTPUT` replaces that report.

For multi-run suites, pass `BENCH_ROUND` to either benchmark target to print the current round and output filename before setup, at major preparation and measurement stages, and after cleanup. The optional label is display-only; it does not repeat the benchmark, modify JSON reports or affect comparisons. For example, a six-round suite can increment the position in the calling shell:

```sh
round=0
for index in btree brin; do
  for concurrency in 32 64 128; do
    round=$((round + 1))
    make benchmark-ping \
      BENCH_ROUND="$round/6" \
      BENCH_EVENT_AGE_INDEX="$index" \
      BENCH_CONCURRENCY="$concurrency" \
      BENCH_OUTPUT="${index}-${concurrency}.json" || break 2
  done
done
```

The JSON report includes the source revision captured before building (with a dirty marker), workload, committed counts, measured throughput, millisecond latency buckets, storage/WAL growth, sampled Docker usage and available counter deltas. The comparison rejects incompatible fixture workloads, unverified reports and unsupported schema versions. Differences in concurrency, client location/platform or application pool budgets produce warnings rather than rejection. It does not establish identical hardware, Docker resource limits or PostgreSQL image digests; keep these constant yourself. Compare repeated runs instead of relying on one noisy measurement. The runner stops if tracked or untracked source changes during the build. Ignored files are not checked; avoid changing build inputs during a run. A failed benchmark does not overwrite an existing output file; use a new filename or remove the old result before rerunning. Do not compare the new measured-only storage figures directly with older warmup-inclusive figures.

### PostgreSQL WAL and table diagnostics

The Docker-backed benchmark requires PostgreSQL 17 or newer for `pg_stat_checkpointer`. It captures effective database settings, cumulative WAL and checkpoint counter differences, per-table insert/update/delete counts, HOT updates, updates moving to a new page, vacuum/analyze counts, estimated live and dead tuples, and table/index allocation at the measurement boundaries. PostgreSQL 19 also exposes `wal_fpi_bytes`, allowing the report to distinguish full-page image bytes from total WAL bytes. Statistics unavailable on earlier supported versions are omitted. The WAL insertion-position difference remains the primary physical WAL-volume measurement. PostgreSQL publishes cumulative statistics asynchronously, so these diagnostic deltas are approximate and may differ from the exact acknowledged ping count. The benchmark does not reset statistics, force checkpoints, run vacuum or alter production durability. The report records effective settings and rejects observed changes or detectable counter resets during a run; individual table/index sizes are included in JSON. Dead tuple counts are estimates, not a measurement of wasted bytes.

To investigate write amplification, first collect a new baseline using the default settings. Keep the workload, image, Echo revision and Docker resource limits fixed. Compare one setting at a time, then test combinations if warranted:

```sh
make benchmark-ping \
  BENCH_SIGNALS=1000000 \
  BENCH_CONCURRENCY=32 \
  BENCH_DURATION=3m \
  BENCH_WARMUP=30s \
  BENCH_OUTPUT=wal-baseline.json
```

```sh
make benchmark-ping \
  BENCH_SIGNALS=1000000 \
  BENCH_CONCURRENCY=32 \
  BENCH_DURATION=3m \
  BENCH_WARMUP=30s \
  BENCH_WAL_COMPRESSION=lz4 \
  BENCH_OUTPUT=wal-lz4.json
```

```sh
make benchmark-ping \
  BENCH_SIGNALS=1000000 \
  BENCH_CONCURRENCY=32 \
  BENCH_DURATION=3m \
  BENCH_WARMUP=30s \
  BENCH_MAX_WAL_SIZE=4GB \
  BENCH_OUTPUT=wal-4gb.json
```

```sh
make benchmark-compare \
  BASELINE=wal-baseline.json \
  CANDIDATE=wal-lz4.json
```

```sh
make benchmark-compare \
  BASELINE=wal-baseline.json \
  CANDIDATE=wal-4gb.json
```

The three optional tuning variables are passed only to the disposable PostgreSQL server. The compare command prints effective setting differences instead of rejecting intentional tuning experiments; existing workload compatibility checks remain in place. Old JSON reports remain readable, but PostgreSQL diagnostics can only be compared when both reports contain them. Compression trades CPU for lower full-page image volume, and increasing `max_wal_size` or `checkpoint_timeout` may increase required WAL disk space and crash recovery time. Allow ample free space, repeat measurements, and do not disable `fsync`, `full_page_writes` or synchronous commits. Use longer runs spanning several checkpoints before drawing conclusions about checkpoint configuration.

### Extended PostgreSQL diagnostics

Set `BENCH_DIAGNOSTICS=true` to preload and create `pg_stat_statements` and enable `track_wal_io_timing` in the disposable PostgreSQL container. WAL write and synchronization counts and cumulative milliseconds are read from `pg_stat_wal` on PostgreSQL 17 and `pg_stat_io` on PostgreSQL 18 and later. Timing is omitted when disabled; average operation time is not transaction commit latency. Statistics are asynchronously published and can lag the measurement boundaries. Timing instrumentation itself has a cost; use matching diagnostic settings for controlled comparisons. The benchmark collects statement counter deltas around the measured phase, ranks the top 20 statements independently by cumulative execution time and by WAL bytes, and periodically groups `pg_stat_activity` observations by backend type, state and wait event. It also reads cumulative CPU and throttling counters directly from the PostgreSQL container's private cgroup v2 namespace before and after load. The PostgreSQL image must include the extension and the host must expose cgroup v2 CPU accounting (`usage_usec`, `throttled_usec` and `nr_throttled`). Missing diagnostic prerequisites or detectable counter resets fail the extended run rather than substituting zero. No server statistics are reset.

```sh
make benchmark-ping \
  BENCH_REPLICAS=1 \
  BENCH_DB_CONNECTIONS=8 \
  BENCH_CPUS=1 \
  BENCH_MEMORY=512m \
  BENCH_SIGNALS=10000 \
  BENCH_CONCURRENCY=64 \
  BENCH_WARMUP=15s \
  BENCH_DURATION=60s \
  BENCH_DIAGNOSTICS=true \
  BENCH_DIAGNOSTICS_INTERVAL=1s \
  BENCH_OUTPUT=diagnostic-r1.json
```

```sh
make benchmark-ping \
  BENCH_REPLICAS=3 \
  BENCH_DB_CONNECTIONS=24 \
  BENCH_CPUS=1 \
  BENCH_MEMORY=512m \
  BENCH_SIGNALS=10000 \
  BENCH_CONCURRENCY=64 \
  BENCH_WARMUP=15s \
  BENCH_DURATION=60s \
  BENCH_DIAGNOSTICS=true \
  BENCH_DIAGNOSTICS_INTERVAL=1s \
  BENCH_OUTPUT=diagnostic-r3.json
```

```sh
make benchmark-compare \
  BASELINE=diagnostic-r1.json \
  CANDIDATE=diagnostic-r3.json
```

The optional `extended_diagnostics` report field contains statement execution counts, cumulative execution time, rows, buffer reads/hits, WAL bytes, grouped backend observations, sample counts and integrated CPU counters. Execution time includes waits and is not CPU time; concurrent SQL can accumulate more execution time than wall-clock duration. Wait-event observations are samples, not exact wait durations or a lock graph. CPU deltas include the PostgreSQL container's background processes and brief diagnostic boundaries. The comparison shows integrated PostgreSQL CPU utilization, CPU milliseconds per successful ping and throttled periods per second when both reports include these fields, and warns if diagnostic settings differ. The optional field does not change the existing report schema version.

### WAL by SQL statement

With extended diagnostics enabled, the compact benchmark output shows the five largest WAL producers. Detailed output shows up to 20. Replay a single saved run with `make benchmark-summary BENCH_REPORTS=throughput.json`. Older reports show a partial ranking using only the statements retained by execution time.

`B/ping` divides each statement’s WAL bytes by all committed pings in the run. `B/call` divides by executions of that statement, so one batched insert can represent many pings. `Share` uses the sum of WAL attributed to all measured top-level statements in the benchmark database, including those grouped under **Other statements**. This sum can differ from cluster-wide WAL growth, which also includes transaction commits and background work.

The JSON report stores the total in `extended_diagnostics.statement_wal.total_bytes` and the largest producers in `extended_diagnostics.statement_wal.top`. The existing `extended_diagnostics.statements` list remains ordered by cumulative execution time.

Extended instrumentation adds overhead, including short-lived sampling connections and statement tracking. Use matching diagnostic settings for diagnostic comparisons, then repeat throughput measurements with diagnostics disabled. Statement text may contain SQL literals; keep reports private and use only the isolated benchmark fixture, never a production database or real credentials. Existing verification and durability settings remain unchanged.

### Single-replica and horizontal scaling baseline

Measure a pool sweep on one combined replica before comparing layouts. Keep CPU, memory, signal count, concurrency, duration, PostgreSQL image and effective WAL settings fixed. Repeat the sweep at least three times with unique filenames and alternate the order to expose thermal or host variance. Then compare 1, 2, 3 and 5 combined replicas at a fixed pool budget per replica; a second experiment can hold the total CPU and connection budgets fixed instead. Additional scheduler and dispatcher connections are outside the application pool budget. Dedicated PostgreSQL and load-generator resources should be sized and measured separately. Use the same hardware and a separate load-generator host for production capacity measurements.

The current runner accepts up to 16 Echo processes and a total pool budget of 90 connections, with at least four connections per process. Larger experiments require explicit PostgreSQL connection-budget configuration instead of bypassing these bounds. For a fair distributed comparison, use the same number of ingestion listeners and pool limit per ingestion process and record the extra server and worker resource cost. Do not infer maximum single-replica capacity or linear scaling from a single run.

### Docker-native load generation

By default, `BENCH_CLIENT_LOCATION=host` runs the HTTP load on the development machine. Set `BENCH_CLIENT_LOCATION=docker` to run the same closed-loop workers in a disposable native Linux container attached to the fixture network. The worker receives target URLs and phase commands over an attached JSON stream; warmup and measurement share the same HTTP transport. Only HTTP ping traffic moves into Docker: the coordinator still runs on the host and collects metrics, PostgreSQL diagnostics, optional profiles and verified history counts. The client image has no Docker socket, mounted source tree or published listener. Image build, process startup and result transfer are outside the measured admission/drain window. The fixture removes the worker and its image on completion or failure.

```sh
make benchmark-ping \
  BENCH_CLIENT_LOCATION=host \
  BENCH_LAYOUT=split \
  BENCH_REPLICAS=4 \
  BENCH_DB_CONNECTIONS=48 \
  BENCH_CONCURRENCY=256 \
  BENCH_INGESTION_BATCH_SIZE=32 \
  BENCH_INGESTION_WORKERS=2 \
  BENCH_DIAGNOSTICS=true \
  BENCH_OUTPUT=client-host.json
```

```sh
make benchmark-ping \
  BENCH_CLIENT_LOCATION=docker \
  BENCH_LAYOUT=split \
  BENCH_REPLICAS=4 \
  BENCH_DB_CONNECTIONS=48 \
  BENCH_CONCURRENCY=256 \
  BENCH_INGESTION_BATCH_SIZE=32 \
  BENCH_INGESTION_WORKERS=2 \
  BENCH_DIAGNOSTICS=true \
  BENCH_OUTPUT=client-docker.json
```

```sh
make benchmark-compare \
  BASELINE=client-host.json \
  CANDIDATE=client-docker.json
```

Both locations report bounded network error categories, effective soft descriptor limits (Linux and macOS), phase process CPU time, lifetime peak RSS (including warmup), Go parallelism, HTTP connection acquisitions by reuse and dial attempts. These observations count transport callbacks, not distinct sockets; late speculative dial callbacks may straddle phase boundaries. Host CPU/RSS include the coordinator; Docker mode measures only the worker process. Neither mode imposes a separate client CPU or memory cap. Failed warmup or measurement phases print diagnostic error counts but never publish a verified success report. Comparisons with older reports omit unavailable client diagnostics. Rerun both locations with the same tooling when quantifying the effect of networking because tracing and WAL timing add measurement overhead.

## Scheduler outage benchmark

Run `make benchmark-scheduler` to use the same disposable stack and ping workload with an additional population of waiting signals (`BENCH_OUTAGE_SIGNALS`, default 10000, range 1–1000000; zero disables the outage). One second after measured ping traffic begins, the load generator arms all additional signals in one committed SQL transaction with the same immediately due schedule deadline. No outage signal receives pings or has assigned receivers. Echo's real elected scheduler must record every missing transition. The fixture update is included in the outage measurement; no missing events are inserted directly.

```sh
make benchmark-scheduler \
  BENCH_SIGNALS=100000 \
  BENCH_OUTAGE_SIGNALS=10000 \
  BENCH_CONCURRENCY=32 \
  BENCH_DURATION=60s \
  BENCH_OUTPUT=outage-baseline.json
```

Repeat after the scheduler change with identical settings.

```sh
make benchmark-scheduler \
  BENCH_SIGNALS=100000 \
  BENCH_OUTAGE_SIGNALS=10000 \
  BENCH_CONCURRENCY=32 \
  BENCH_DURATION=60s \
  BENCH_OUTPUT=outage-bounded.json
```

```sh
make benchmark-compare \
  BASELINE=outage-baseline.json \
  CANDIDATE=outage-bounded.json
```

Set `BENCH_SCHEDULER_BATCH_SIZE` to change the application scheduler transaction limit (default `256`, range 1–1024). The runner passes it to every Echo process and records it in the JSON report; older reports omit this metadata. The comparator permits different scheduler batch sizes. Set `BENCH_EXPECTED_BATCH_SIZE` to the same value when verifying the bounded scheduler. The benchmark rejects a completed outage if the number of scheduler processing calls is below the theoretical minimum for that batch size. Leave `BENCH_EXPECTED_BATCH_SIZE` at zero to disable the minimum-call assertion; the scheduler still uses its configured bound. Progress is printed during admission and approximately every five seconds while the outage drains. A timeout reports the phase and the last observed committed count.

The report includes bulk admission time, observed processing time after admission returns, observed completion time from admission start, and maximum sampled outstanding deadline lag. Processing time is derived from the two saved durations, so existing JSON reports remain comparable; scheduler work may begin before the admission command returns. The load generator samples committed progress approximately every 500 ms using a separate PostgreSQL session, so completion includes observation delay and the sampled lag is not an exact maximum. HTTP throughput and latency cover the entire measured window, including the period after the outage drains, not just the outage itself. The benchmark fails if the outage does not drain during the window, if the committed scheduler count differs from the fixture count, if any expected missing event is absent or duplicated, or if any healthy signal is missing at the final check. The diagnostic SQL and fixture writes contribute to measured CPU and WAL growth. Outage reports cannot be compared with ping-only reports; the additional signal count is part of the workload identity. Increase `BENCH_DURATION` equally for both candidates if the outage cannot drain within the admission window. Large outages generate substantial temporary history. The benchmark excludes notification delivery and does not model all signals recovering simultaneously.

## Coverage

`make cover` measures ordinary per-package coverage. Without `ECHO_TEST_DATABASE_URL`, database-dependent tests are skipped. Use `make cover-all` to start a disposable PostgreSQL instance and measure cross-package coverage of `internal/` across all Go test packages. An explicitly supplied disposable `ECHO_TEST_DATABASE_URL` is reused instead. The HTML report opens automatically; `go tool cover -func=coverage.out` lists individual functions. Never use a production database for either test target.

## Frontend

The frontend (`web/`) and browser tests (`test/e2e/`) are independent npm projects, each with its own `package.json`, `package-lock.json`, `tsconfig.json` and local `node_modules/`. Frontend builds install only frontend dependencies; browser tests install their own Playwright and TypeScript dependencies. TypeScript sources live in `web/src/`, and the Playwright configuration lives in `test/e2e/playwright.config.ts`. `make frontend` checks them and bundles them with esbuild to `web/static/js/app.js`. The build also copies the pinned Scalar standalone browser bundle and compiles the separate API reference entry point into `web/static/js/`. These generated assets are ignored by Git and embedded in the Go binary at compilation time. `make build`, `make run`, `make test` and the release pipeline build it automatically. A direct `go build`, `go run` or `go test` from a clean checkout requires `make frontend` first.

```sh
make frontend
make frontend-watch                                # Rebuild on edits; restart Echo to re-embed changes
make typecheck                                     # Frontend and Playwright strict TypeScript checking
make test-e2e                                      # Browser integration tests in isolated Compose stacks
make test-e2e E2E_ARGS="pause.spec.ts --workers=1" # Run a focused test file
make test-e2e-ui                                   # Interactive Playwright runner
```

The Makefile tracks each dependency installation separately and reuses the generated frontend bundle until its source files, build configuration or installed frontend dependencies change. `make node-deps` installs both projects; `make frontend` and `make frontend-watch` install only the frontend project. `make playwright` and `make typecheck-playwright` install only the browser test project. `make clean` removes the bundle and build stamp. `make check` shares prerequisites across tests and linting; `make check-all` adds the reliability and browser suites. The E2E targets type-check the test code on the host and build the application inside Docker, rather than building the host frontend again.

To work directly with the npm projects, use `npm --prefix web ci --include=dev` and `npm --prefix web run build`, or `npm --prefix test/e2e ci --include=dev`, `npm --prefix test/e2e run install:browser` and `npm --prefix test/e2e run test:e2e`. Run dependency updates in the owning directory and commit its manifest and lockfile together. Browser test results remain in the repository-level `test-results/` directory.

Docker builds the frontend in a separate Node.js stage. The final runtime image and release binaries need no Node.js installation. Playwright is not part of the runtime.

## Browser test isolation and performance

Playwright global setup builds the shared Go stack tool and uniquely tagged Echo and trusted-proxy images once, removing them in global teardown. Every test still starts its own Compose project, PostgreSQL database volume, application and browser context. Tests can run in parallel without sharing persisted application state or credentials. The suite reserves loopback ports across its workers to avoid allocating the same port twice. The Go stack tool owns Compose lifecycle, readiness, port reservations and cleanup; Playwright receives JSON endpoints and uses subprocess commands to request fixtures. Failed tests print service logs.

Local runs default to four workers and CI to two. Override the count with `make test-e2e E2E_ARGS="--workers=2"` or use `E2E_ARGS="--workers=1"` for debugging. Screenshots remain non-parallel. OIDC and proxy tests retain their separate authentication stacks. If Docker runs short of memory, lower the worker count. In Playwright UI mode, rerun global setup (after global teardown) or restart the UI session after changing application code, so tests use a newly built image.

Execution tests advance Playwright's browser clock to exercise periodic refresh without real-time sleeps; the real backend still receives the same HTTP reports. Other tests reload explicitly when they only need to verify persisted state.

## Authentication E2E tests

Run `make test-e2e-auth` to exercise trusted proxy and OIDC authentication using the same isolated Playwright stacks as the other browser tests. `make test-e2e` includes these tests as well. CI runs the authentication subset in a separate job.

Each test creates a fresh PostgreSQL volume and allocates loopback ports. The proxy fixture uses synthetic Basic credentials, strips caller-supplied identity headers, and injects verified test identities from a loopback connection to Echo. Tests also attempt direct access to Echo with forged headers, verify exact allowed-group matching and exercise manual approval and account disabling. This ingress is only for tests; do not deploy it.

OIDC uses Keycloak 26.8.2 with an imported disposable realm, an exact redirect URI, a generated confidential client secret and a group claim mapper. Keycloak shares Echo's network namespace so both browser and server use the same issuer URL. The tests exercise the real login form, PKCE, invalid callbacks, rejected groups, local recovery and server-side logout. No external identity provider, Snitch extension or Warden instance is required. The fixture removes containers, volumes and temporary realm files on completion.

## Documentation

The documentation is built by the Kumbuka CLI from `docs/site.yaml`, with Markdown in `docs/content` and branding in `docs/assets/`. Browser captures go in `docs/assets/screenshots/` and performance diagrams in `docs/assets/benchmarks/`. Run these commands from the repository root:

```sh
make build-docs
make serve-docs
```

The Makefile installs a pinned CLI using the existing dev-tools release installer. The preview command watches sources and automatically rebuilds. Open the local URL printed by the CLI. The output directory, `docs/site`, is generated and ignored by Git.

The Pages workflow builds documentation on pull requests and deploys it from the `main` branch using GitHub Actions. In repository Settings → Pages, choose GitHub Actions as the source. If the repository owner, name or default branch changes, update the site URL and workflow branch accordingly.

Keep `docs/openapi.yaml` synchronized with the actual REST routes and schemas. The route coverage test records the real API registrations and compares them with the specification in both directions. The same YAML is embedded in Echo and served at `/api/openapi.yaml` with the deployment-specific server URL. Update documentation when a change alters behaviour, flags, permissions or deployment requirements.

## Interactive demo data

Stop any running local Echo process, then run `make seed` followed by `make run`. The seed starts the same PostgreSQL service and uses the saved development ports and encryption key. A Go command applies migrations and writes the demo directly using Echo's PostgreSQL storage and execution lifecycle. It does not start an HTTP server, build frontend assets, launch Playwright or require administrator credentials. PostgreSQL remains available to `make run`.

The default demo profile creates Demo Infrastructure and Demo Applications groups, three editable dummy webhook receivers and six signals, with 289 five-minute pings, 17 measured backup executions (including one failure and three runtime anomalies), a failed snapshot, a running search index and a paused certificate signal. Synthetic timestamps pass through the real report logic, including degradation and notification admission. Pending notifications are processed when the normal dispatcher starts. The seed inserts the fixture in one transaction. An existing complete fixture is left unchanged, while partial fixtures or conflicting names and aliases are rejected. No resources are deleted or overwritten. To refresh the examples, remove only the demo resources first and run the seed again.

On a fresh database, the command creates `admin` with a randomly generated 16-character password and prints the credentials once. Existing accounts and passwords remain unchanged, and no password is required for seeding an initialized database. This is a local development utility, not a production bootstrap procedure.

By default dummy receivers use the local management health endpoint. To inspect real webhook payloads, supply a disposable HTTP collector on your host, for example `make seed DEMO_RECEIVER_URL=http://127.0.0.1:9000/your-receiver-path`. Replace the port and path with your Hookglass endpoint. Hookglass is not provisioned automatically. A repeated seed does not update existing receiver URLs; edit them in the UI or remove the demo resources before reseeding.

Use `make seed-isolated` for the former disposable Docker demo workflow. It prints its own application URL and credentials and retains a separate database. In that mode, use a container-reachable collector URL such as `http://host.docker.internal:9000/your-receiver-path`. `make seed-down` only removes the isolated demo and its volume, using the private ignored `bin/.demo/stack.json` file (legacy `stack.env` is supported for cleanup); it never deletes the regular development database.

### Fixture profiles and test infrastructure

| Profile       | Purpose                                                                                                      |
| ------------- | ------------------------------------------------------------------------------------------------------------ |
| `minimal`     | Six predictable browser-test signals without execution history                                               |
| `screenshots` | Curated execution and degradation examples                                                                   |
| `demo`        | Curated examples plus one day of historical pings (default)                                                  |
| `large`       | 40 additional signals with 28 measured executions each, including failures and degradation/recovery patterns |

Run `make seed SEED_PROFILE=large` or `make seed-isolated SEED_PROFILE=large`. Use `SEED_RANDOM_SEED` (default `1`) for deterministic duration variation and `SEED_REFERENCE_TIME` (optional RFC3339 timestamp) to anchor historical activity. With a historical reference time, live scheduler deadlines can already be overdue. Existing complete fixtures are never replaced; remove only the example groups and resources before selecting a different profile. The seed controls timing only. Credentials and resource IDs still vary.

Shared Go test infrastructure lives under `test/internal/docker`, `test/internal/stack`, `test/internal/fixture` and `test/internal/profile/protocol`. Tool-specific implementations live under each tool’s own `internal/` directory; the shared profiling protocol is available to both the benchmark runner and the private profiling server. The latter embeds the shared YAML resource definitions and applies activity through the trusted storage transaction API; production PostgreSQL code does not contain example definitions. `test/seed/cmd`, `test/stack/cmd`, `test/reliability/cmd` and the benchmark harness provide command entry points. Browser-specific tests and screenshots remain under `test/e2e`. The benchmark uses dedicated bulk SQL fixtures rather than UI example data. The trusted proxy is a separate test-only Go executable.

## Screenshots

Run `make screenshots` from the repository root to regenerate documentation screenshots in `docs/assets/screenshots/`. The dashboard image is used by the root README. It requires Go, Node.js, npm, and Docker Compose. Playwright installs its own Chromium browser; the screenshot target does not require a separately running Echo instance.

The Playwright screenshot test requests the shared Go `screenshots` profile after browser setup. It reuses the YAML resource definitions and the same timestamp-aware report lifecycle as the development seeder, including measured executions, anomalies, failure diagnostics and notification admission. The browser tests use the smaller `minimal` profile. Both use independent disposable databases. TypeScript handles browser interactions, not historical data generation.

Example receiver destinations point to the isolated application's own health endpoint; no external notification services are contacted. Rendering a notification preview does not send it. The fixture removes its containers and database volume when finished, leaving the development database untouched. The OIDC screenshots use a separate Echo instance with Keycloak and automatic registration disabled. They show a pending sign-in and the linked identity after approval. The other screenshots share one instance with local authentication.

The generated files are:

| File                         | Content                                                            |
| ---------------------------- | ------------------------------------------------------------------ |
| `dashboard.png`              | Active, running, missing, waiting and paused example signals       |
| `signal-overview.png`        | Health, availability, ping URLs and configuration link             |
| `signal-configuration.png`   | Signal editor with runtime monitoring and failure messages enabled |
| `signal-executions.png`      | Runtime chart, statistics and execution diagnostics (7-day window) |
| `signal-activity.png`        | Operational events and a stored failure diagnostic                 |
| `signal-paused.png`          | Paused signal and resume controls                                  |
| `signal-badges.png`        | Sharing settings and badge previews                                |
| `status-group.png`         | Public group status                                                |
| `status-page.png`          | Public signal status                                               |
| `receivers.png`            | Group receivers                                                    |
| `receiver-overview.png`    | Receiver details and latest delivery                               |
| `receiver-configuration.png` | Saved receiver editor                                              |
| `notification-preview.png` | Slack Bot template preview without sending a notification          |
| `history.png`              | Expanded notification delivery attempts                            |
| `groups.png`               | Group administration                                               |
| `group-settings.png`       | Group settings and member roles                                    |
| `global-receivers.png`     | Instance-managed receivers                                         |
| `global-secrets.png`       | Global credential references and receiver usage                    |
| `group-secrets.png`        | Group credential references and receiver usage                     |
| `api-tokens.png`           | Instance token list without the issued credential                  |
| `preferences.png`          | Appearance, profile and password settings                          |
| `users.png`                | Local accounts and authentication settings                         |
| `new-user.png`             | New local user dialog                                              |
| `pending-sign-ins.png`     | Verified OIDC sign-in awaiting approval                            |
| `oidc-identities.png`      | OIDC identity linked to a local account                            |
| `maintenance.png`          | Housekeeping and retention settings                                |
| `system.png`               | Instance and database metrics after a refresh                      |

Review the images before committing them. Each existing image is replaced only after its capture succeeds. Run `make screenshots` before building the documentation if the generated images are missing, and commit the new and updated files in `docs/assets/screenshots/` together with their documentation references.

## Inspect a retained benchmark database

Run a normal benchmark with `BENCH_KEEP_DATABASE=true` to retain the populated disposable PostgreSQL container after a successful run. Echo containers, the benchmark image and the temporary network are removed as usual. Copy the printed container name into `PG` to inspect the database with `psql`; use `BENCH_EXPLAIN=true` to capture plans for the actual workload rather than replaying obsolete query variants.

```sh
make benchmark-ping \
  BENCH_KEEP_DATABASE=true \
  BENCH_DIAGNOSTICS=true \
  BENCH_OUTPUT=inspection.json
PG=echo-benchmark.REPLACE-postgres
docker exec -it "$PG" psql -X -U postgres -d postgres
docker rm -fv "$PG"
```

Retained containers consume disk and memory until explicitly removed.

## Live query plans and populated database benchmarks

Use `BENCH_EXPLAIN=true` to preload `auto_explain` in the disposable PostgreSQL container and sample actual execution plans, including buffer usage, without logging bind parameter values. The default `BENCH_EXPLAIN_SAMPLE_RATE=0.001` samples approximately 0.1% of statements (decimal fraction greater than zero and at most one). Per-node timing is disabled; plan logging still introduces overhead. The runner also logs automatic vacuum/analyze activity and saves timestamped PostgreSQL logs as `<report>.postgres.log` in the results directory, including on failure when the container is available. Use only disposable benchmark fixtures. These logs are diagnostics, not official performance results. `BENCH_KEEP_DATABASE=true` remains independent.

`BENCH_HISTORY_PER_SIGNAL=100` inserts 100 ordinary ping events per healthy signal before warmup, using the real migrated schema. The fixture seeds chunks directly without replaying historical monitoring transitions. Zero (default) starts with empty ordinary ping history. The limit is 1000 per signal and 10 million seeded events in total. Statistics are refreshed after fixture preparation. The benchmark verifies retained ping events plus cumulative overwritten and pruned counts from consistent measurement-boundary snapshots, excluding seeded and warmup pings. `BENCH_ANALYZE_AFTER_WARMUP=true` additionally analyzes the fixture tables after warmup, before baseline counters and measurement; it is disabled by default. Compare runs with identical seeded populations. The comparator warns about live plan logging or mismatched post-warmup analysis settings.

```sh
make benchmark-ping \
  BENCH_REPLICAS=1 \
  BENCH_DB_CONNECTIONS=8 \
  BENCH_CPUS=1 \
  BENCH_MEMORY=512m \
  BENCH_SIGNALS=10000 \
  BENCH_CONCURRENCY=64 \
  BENCH_DURATION=180s \
  BENCH_WARMUP=15s \
  BENCH_DIAGNOSTICS=true \
  BENCH_EXPLAIN=true \
  BENCH_KEEP_DATABASE=true \
  BENCH_OUTPUT=eligibility-live-cold.json
```

```sh
make benchmark-ping \
  BENCH_REPLICAS=1 \
  BENCH_DB_CONNECTIONS=8 \
  BENCH_CPUS=1 \
  BENCH_MEMORY=512m \
  BENCH_SIGNALS=10000 \
  BENCH_CONCURRENCY=64 \
  BENCH_DURATION=180s \
  BENCH_WARMUP=15s \
  BENCH_DIAGNOSTICS=true \
  BENCH_EXPLAIN=true \
  BENCH_ANALYZE_AFTER_WARMUP=true \
  BENCH_KEEP_DATABASE=true \
  BENCH_OUTPUT=eligibility-live-analyzed.json
```

```sh
make benchmark-ping \
  BENCH_REPLICAS=1 \
  BENCH_DB_CONNECTIONS=8 \
  BENCH_CPUS=1 \
  BENCH_MEMORY=512m \
  BENCH_SIGNALS=10000 \
  BENCH_CONCURRENCY=64 \
  BENCH_DURATION=180s \
  BENCH_WARMUP=15s \
  BENCH_DIAGNOSTICS=true \
  BENCH_EXPLAIN=true \
  BENCH_HISTORY_PER_SIGNAL=100 \
  BENCH_KEEP_DATABASE=true \
  BENCH_OUTPUT=eligibility-live-populated.json
```

Inspect actual plan shapes and autoanalyze timestamps with `grep -A 30 'Query Text: SELECT NOT EXISTS' test/benchmark/results/eligibility-live-cold.json.postgres.log` and `grep 'automatic analyze' test/benchmark/results/eligibility-live-cold.json.postgres.log`. Extended diagnostics or live plan sampling also record `measurement_started_at` (UTC) and `successful_per_second` in the JSON report. Element zero counts acknowledgements completing in the first second; zero-traffic intervals are represented by zero, and the final partial second includes drain completions. Compare those timestamps with PostgreSQL log timestamps; these are completed-request counts, not offered arrival rates. Ordinary runs do not collect the timeline. Repeat with live plan sampling disabled for throughput measurements.

### Bounded ping history

Run the production writer for an hour with a limit of 500 pings per signal. The benchmark defaults to `BENCH_PING_HISTORY_LIMIT=0`, which disables count retention. Echo itself defaults to 1,000.

```sh
make benchmark-throughput \
  BENCH_DURATION=1h \
  BENCH_PING_HISTORY_LIMIT=500 \
  BENCH_OUTPUT=throughput-ring-16-1h.json
```

With a positive limit, the runner checks each signal’s retained count and slot positions before and after measurement. The [prototype results](performance.md#ping-history-benchmarks) explain why Echo uses 16 timestamps per row.

The event index tests below seed `signal_events` directly to measure age-based cleanup. They exercise a different table from the ping ring.

### Event history index experiment

Migration 009 replaces the global timestamp B-tree with `signal_events_retention_brin` using 32-page ranges and autosummarization. Allow time for an index build that blocks writes during migration. The per-signal B-tree and identity primary key remain. The benchmark defaults to `BENCH_EVENT_AGE_INDEX=brin`. Select `btree` to restore the previous index in the disposable database. Both layouts now use the same ID-based deletion algorithm.

Each pass finds the minimum and maximum expired event IDs once, then walks primary key ranges of up to 32,000 IDs and deletes at most 1,000 events per transaction. Every deletion still checks the timestamp and delivery references. A later pass revisits locked rows and backdated inserts. The initial bounds scan is subject to the statement timeout, and widely scattered expired IDs can require many windows within the maintenance budget. Compare both ingestion and cleanup before considering a migration.

Set `BENCH_EXPIRED_HISTORY_PER_SIGNAL=100` to seed an additional 100 ordinary ping events per healthy signal 31 days in the past, before recent history. The total seed population remains bounded to ten million rows. This experiment requires `BENCH_PING_HISTORY_LIMIT=0` and uses the normal 30-day age policy. The benchmark verifies the expired population at the initial measurement snapshot and requests a real maintenance pass just before starting measured ingestion. Subsequent incomplete passes follow the normal cooperative retry policy. Both boundary snapshots record exact `ping_history.before.expired` and `ping_history.after.expired` counts alongside retained and cumulative pruned counts. An incomplete age drain is a valid benchmark result; deletion of recent pings or disagreement with committed pruning counters is not. Compare equal expired populations, durations and fixture settings. For large workloads also inspect deferred event batches and sampled plans (`BENCH_EXPLAIN=true`) in separate diagnostic runs.

Run `make benchmark-retention` to compare B-tree and BRIN under ingestion with 100,000 signals and count retention disabled. Each scenario runs both layouts and prints a comparison. Reports are saved as `retention-<scenario>-<index>.json` in the benchmark results directory.

| Scenario    | Recent pings per signal | Expired pings per signal | Insertion order                  | Measurement |
| ----------- | ----------------------: | -----------------------: | -------------------------------- | ----------: |
| `scattered` |                      90 |                       10 | One expired ping every ten rows  |         60s |
| `backlog`   |                      50 |                       50 | Five million expired pings first |        180s |

For individual runs, set `BENCH_SCATTER_HISTORY=true` with positive recent and expired counts to interleave both populations. The default is chronological seeding. Check expired pings remaining and deferred maintenance batches before comparing WAL per ping, since incomplete cleanup reduces deletion work.

Before migration 009, the scattered benchmark cleared one million expired events with both implementations. In the three-minute backlog run, BRIN with ID windows cleared five million events while chronological B-tree pruning left 569,000. Those runs changed both the index and the pruning algorithm.

### Native signal UUID storage

Native UUID signal identifiers reduce the physical size of signal identifiers and their foreign keys. Explicitly select the B-tree age index when comparing a textual-ID baseline with the native-ID candidate. Keep fixture history, batch settings, resource budgets and measurement duration identical. Compare the per-signal history index growth, event heap allocation growth, WAL bytes per ping, acknowledged throughput, latency, and complete age/count retention results. Total allocation includes page occupancy and vacuum effects, so do not infer a measured storage saving from the UUID width alone.

### Durable ingestion batch experiments

The benchmark runner forwards `BENCH_INGESTION_BATCH_SIZE` (default `64`), `BENCH_INGESTION_BATCH_DELAY` (`2ms`), `BENCH_INGESTION_WORKERS` (`2`) and `BENCH_INGESTION_QUEUE_SIZE` (`4096`) to every fixture process; only ingestion roles start queues. Enabled settings are included in the JSON report under `ingestion`. Set `BENCH_INGESTION_BATCH_SIZE=0` explicitly for a synchronous baseline. Compare that baseline and a batched candidate using identical fixture, concurrency, history, PostgreSQL durability settings and resource budgets. The comparator reports the observed mean collected batch size and the report retains queue wait, duration, fast-path committed, fallback, rejected and failed counters. Mean batch size is the sum divided by the count of collected batches; it is not the number of successful writes per transaction when fallbacks occur.

The batch processor locks signal configurations in canonical order, bulk-loads the current joined snapshots in a separate statement, checks execution eligibility in one set-based query, and pipelines a bulk state update and ordinary event insert using typed arrays and `unnest()`. The statements run in one shared transaction; row-level lifecycle triggers finish before the history insert. Eligible duplicate targets share a runtime state update while preserving individual history rows; complex lifecycle transitions use the original synchronous path. No COPY or external queue is required. Validate the reliability suite and compare database history against acknowledged reports when changing batching behavior.

The benchmark also collects the fixed fallback-reason series from `echo_ingestion_fallback_reasons_total`. When present, every reason must be available and their sum must equal the aggregate fallback counter at the drained measurement boundary. Older reports without reasons remain comparable; missing reason measurements appear as `n/a`, not zero. The comparator includes fallback percentage and mean batch duration. Inspect individual reason rates before changing batching or locking policy: `FOR UPDATE SKIP LOCKED` deliberately routes contended targets to synchronous processing so independent targets can commit without waiting. `target_unavailable` also covers unknown or changed addresses, so interpret it in the context of the fixture. See [Monitoring and metrics](../administration/monitoring.md#ingestion-batch-diagnostics).

Eligible duplicate reports now share a runtime state update, not a history row. Compare identical workloads with 10,000, 1,000, 100 and 10 target signals to assess repeated-target contention. Keep the total concurrency and batch configuration fixed. Inspect `signal_state updates/ping`, the fallback reason rates, throughput, latency and WAL bytes/ping; the historical `duplicate_target` series remains exposed at zero for comparison. Contended signals still use the synchronous path. The benchmark continues to verify one retained or pruned ping per acknowledged ordinary report.

### Retention under sustained ingestion

Run the [bounded history benchmark](#bounded-ping-history) twice on the same revision, once with the limit enabled and once with `BENCH_PING_HISTORY_LIMIT=0`. Use different output filenames. Compare throughput over the final five minutes, p99 latency, WAL per ping and disk usage.

With `BENCH_DIAGNOSTICS=true`, `extended_diagnostics.history_samples` records allocated bytes, estimated live and dead chunks and cumulative deletions. For exact ping counts, use `ping_history.before` and `ping_history.after`. PostgreSQL can reuse space after vacuum without shrinking the files.

### Go runtime profiling

Use `BENCH_PROFILE=cpu` or `BENCH_PROFILE=allocs` to find application CPU and allocation hotspots. Profiling is disabled by default (`BENCH_PROFILE=off`). The runner uses `test/profile/Dockerfile` to build the benchmark-only executable from `test/profile/cmd` when requested. Unprofiled runs use the production Dockerfile; the normal Echo executable and release images have no profiling listener. The fixture publishes a dedicated authenticated port on host loopback only, uses a random per-run bearer token, and profiles the first ingestion replica. The public application and management listeners are unchanged. Profiles can contain internal implementation details and should be kept private.

| Mode     | Capture                                                                                              |
| -------- | ---------------------------------------------------------------------------------------------------- |
| `cpu`    | Sample CPU usage during the selected interval.                                                       |
| `allocs` | Sample allocation count and byte deltas during the selected interval; not exact allocation counters. |
| `heap`   | Sample live heap at the end of the selected interval without forcing a GC.                           |
| `mutex`  | Sample contention during the interval (one in five events on average).                               |
| `block`  | Sample blocking during the interval (approximately one event per millisecond blocked).               |
| `trace`  | Runtime execution trace; use a separate short diagnostic run (maximum 10 seconds).                   |

`BENCH_PROFILE_DURATION` defaults to `20s`, accepts whole seconds from `1s` to `60s`, and must be at least two seconds shorter than `BENCH_DURATION`. Trace requires an explicit duration of at most `10s`. The collector starts approximately one second after measured traffic begins, after warmup and optional post-warmup analysis. Timed profiles capture the requested interval, while heap waits for that interval and takes a snapshot. Mutex and block sampling are enabled only in their selected fixture process; their interval profiles subtract cumulative samples before the requested capture. The collector cancels an unfinished capture when measured traffic ends. A capture failure prevents publishing a successful profiled report. The normal acknowledgement and database verification remain enabled. Profiling introduces overhead, so use these reports for diagnosis, not as throughput baselines. Only one mode is collected per run; compare application performance separately with profiling disabled.

```sh
make benchmark-ping \
  BENCH_CPUS=1 \
  BENCH_MEMORY=512m \
  BENCH_DB_CONNECTIONS=12 \
  BENCH_SIGNALS=10000 \
  BENCH_CONCURRENCY=128 \
  BENCH_DURATION=60s \
  BENCH_WARMUP=15s \
  BENCH_HISTORY_PER_SIGNAL=100 \
  BENCH_ANALYZE_AFTER_WARMUP=true \
  BENCH_DIAGNOSTICS=true \
  BENCH_MAX_WAL_SIZE=4GB \
  BENCH_WAL_COMPRESSION=off \
  BENCH_INGESTION_BATCH_SIZE=32 \
  BENCH_INGESTION_WORKERS=4 \
  BENCH_PROFILE=cpu \
  BENCH_PROFILE_DURATION=30s \
  BENCH_OUTPUT=profile-cpu.json
```

```sh
make benchmark-ping \
  BENCH_CPUS=1 \
  BENCH_MEMORY=512m \
  BENCH_DB_CONNECTIONS=12 \
  BENCH_SIGNALS=10000 \
  BENCH_CONCURRENCY=128 \
  BENCH_DURATION=60s \
  BENCH_WARMUP=15s \
  BENCH_HISTORY_PER_SIGNAL=100 \
  BENCH_ANALYZE_AFTER_WARMUP=true \
  BENCH_DIAGNOSTICS=true \
  BENCH_MAX_WAL_SIZE=4GB \
  BENCH_WAL_COMPRESSION=off \
  BENCH_INGESTION_BATCH_SIZE=32 \
  BENCH_INGESTION_WORKERS=4 \
  BENCH_PROFILE=allocs \
  BENCH_PROFILE_DURATION=30s \
  BENCH_OUTPUT=profile-allocs.json
```

The optional `profile` report object records mode, requested duration, replica, capture request/completion times and a unique artifact filename relative to the report directory. Captures are written with private file permissions alongside the JSON; a failed run does not overwrite an older report's artifact. Successful captures may remain for diagnosis even if a later verification fails. Unprofiled reports omit the object. The comparator warns when either report was profiled. Use `jq` to resolve the filenames instead of guessing the unique suffix.

```sh
results=test/benchmark/results
cpu="$results/$(jq -r .profile.file "$results/profile-cpu.json")"
allocs="$results/$(jq -r .profile.file "$results/profile-allocs.json")"
go tool pprof -top "$cpu"
go tool pprof -top -cum "$cpu"
go tool pprof -top -alloc_space "$allocs"
go tool pprof -top -alloc_objects "$allocs"
go tool pprof -http=127.0.0.1:0 "$cpu"
```

For a trace, run with `BENCH_PROFILE=trace BENCH_PROFILE_DURATION=5s` and open the reported `.trace` artifact with `go tool trace -http=127.0.0.1:0`. CPU, mutex and block profiles can be examined with `go tool pprof -top`; heap supports `-inuse_space` and `-inuse_objects`. Function names and source positions are embedded in Go profiles, so a separate executable is not required for top reports. Inspect the hottest callers and allocation sites before changing ingestion or database architecture.

Ordinary batch ingestion locks configuration rows and reads minimal joined signal snapshots, then checks execution eligibility and persists state and history in bulk. Worker-owned buffers and collection timers are reused between batches; processors must not retain the borrowed input slice.

### Signal configuration and runtime persistence

`signals` owns signal identity, group, display configuration, credentials, execution policy and schedule configuration. `signal_state` owns arming, check-in timestamps, cron deadline, outage and failure state, monitoring history boundary and pause state. It has the same primary key as `signals`; a cascading foreign key removes state with its configuration, while a deferred reverse foreign key ensures every signal has one state row at commit. Schedule interval and grace period are derived inputs maintained by a configuration trigger to support an immutable generated deadline in the runtime table. They are not separately configurable. Monitoring-start and selective wakeup triggers run on `signal_state`.

The configuration row remains the canonical serialization lock for reports, scheduler processing, edits, transfers and assignment mutations. Batch reports acquire configuration locks in sorted ID order and then read joined state in a separate READ COMMITTED statement, so a report committed while lock acquisition was blocked cannot leave a stale runtime snapshot. Ordinary reports write only runtime state and history; static edits without schedule or arming changes do not rewrite state. The extra state-read statement is a deliberate consistency tradeoff. Configuration row locking can still generate WAL. The exact runtime deadline is unindexed; only the conservative `next_check_at` field is indexed, allowing ordinary healthy reports to qualify for HOT updates when the page has sufficient space. The runtime table uses fillfactor 80.

Benchmark fixtures initialize both relations, and the comparator reports combined signal index growth, relation growth, dead tuples and update counts when comparing split and combined schemas. Inspect both `public.signals` and `public.signal_state` under the report's `postgres.tables`; comparing only `signals` would hide the moved allocation. The primary success criterion is unchanged reliability and reduced combined storage and WAL per ping, not a higher single-CPU peak rate alone.

### Lazy scheduler check benchmarks

The normal ping fixture uses a 24-hour schedule with one hour of grace. Its 60-second measurement isolates healthy ingestion and runtime index maintenance; it does not exercise recurring early scheduler checks. Inspect `public.signal_state` HOT updates, new-page updates, the schedule index allocation growth, combined signal allocation, PostgreSQL CPU and WAL bytes per acknowledged ping. The comparator recognizes both `signal_state_schedule_deadline` and its replacement `signal_state_next_check`. For outage processing under concurrent pings, run `make benchmark-scheduler` with the same load settings and a nonzero `BENCH_OUTAGE_SIGNALS`. Scheduler candidate counters include early checks that did not produce an outage, while scheduler lag continues to measure actual overdue deadlines. Verify recurring early-check and deadline transitions with the PostgreSQL reliability tests; compare longer retention-enabled runs separately.

### Test tool command-line configuration

The Go test tools use Tinyflags for typed CLI flags, validation and help. Existing Make targets and environment overrides (`BENCH_*`, `SEED_*`, `DEMO_*`, and `ECHO_TEST_DATABASE_URL`) retain their names. Explicit flags override environment values. The stack command uses named flags instead of the former positional subprocess protocol; the Playwright fixture invokes the same command tree.

```sh
go run ./test/stack/cmd --help
go run ./test/stack/cmd up --help
go run ./test/seed/cmd --help
go run ./test/reliability/cmd --help
go run ./test/benchmark/cmd/harness --help
go run ./test/benchmark/cmd/harness ingestion --help
go run ./test/benchmark/cmd/harness summary --help
```

The reliability command accepts package patterns as positional arguments only in coverage mode. Seed encryption keys and database URLs should continue to be supplied through the existing environment variables rather than command-line arguments.
