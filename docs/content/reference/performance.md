# Performance

Echo uses bounded, durable PostgreSQL transactions for ordinary ping ingestion and set-based deadline processing with a single elected scheduler. The defaults prioritize useful throughput, short collection delays, limited concurrent database work and predictable transaction sizes rather than the highest result in a single synthetic benchmark.

## Benchmark highlights

| Workload                                                            | Committed pings/sec | p99 latency | Revision  |
| ------------------------------------------------------------------- | ------------------: | ----------: | --------- |
| One combined Echo process                                           |        About 25,300 |       23 ms | `b43d92a` |
| Four ingestion replicas, one server and one combined worker process |              95,653 |       27 ms | `ffe490e` |

The distributed result is the median of three 60-second runs for the fastest of six ingestion profiles. The single-process result is one earlier measurement. Both workloads used ordinary unauthenticated pings and recorded zero failed requests. The different revisions, signal populations, client locations, concurrency and database settings mean these two headline results do not constitute a controlled horizontal scaling comparison. In a separate workload, a single elected scheduler processed 100,000 overdue signals in 8.812 seconds including fixture admission while healthy signals continued receiving pings.

**Committed throughput, not queue admission:** Echo acknowledges ordinary pings only after their PostgreSQL transactions commit. The benchmark counts verified successful responses, not submitted requests or events accepted into an in-memory queue. It does not relax PostgreSQL commit durability to obtain higher throughput. This is a local single-database fixture, not a measurement of synchronous database replication or failover.

## Benchmark environment

The headline distributed result was recorded at revision `ffe490e914d1e64348af5eb72d6e1d006008d335` on a local ARM64 Docker environment. The current `make benchmark-throughput` preset uses BRIN for event age. Set `BENCH_EVENT_AGE_INDEX=btree` to reproduce the historical index layout. Both modes now prune by ID windows.

| Parameter                              | Distributed benchmark settings                                                      |
| -------------------------------------- | ---------------------------------------------------------------------------------- |
| Load generator                         | Native Linux ARM64 Docker container on the fixture network                         |
| Echo topology                          | Split: 4 ingestion processes, 1 server, 1 scheduler/dispatcher/maintenance process |
| Echo resources                         | 1 CPU and 512 MiB per process (6 CPU and 3 GiB limits in total)                    |
| Database                               | Shared PostgreSQL 19 container                                                     |
| Application database pool budget       | 72 connections, 12 per Echo process; dedicated listener connections excluded       |
| WAL compression / maximum WAL size     | LZ4 / 16 GB                                                                        |
| Healthy signals                        | 100,000 interval signals                                                           |
| Seeded ping history                    | 100 recent events per signal (10 million in total, before warmup)                  |
| Concurrent clients                     | 1,024 closed-loop workers                                                          |
| Warmup / measurement                   | 15 seconds / 60-second admission window plus final drain                           |
| Ingestion batch size / delay / workers | 128 / 5ms / 2 per ingestion process (8 workers total)                              |
| Ingestion queue size                   | 4096 per ingestion process                                                         |
| Scheduler batch size                   | 100                                                                                |
| Event age index                        | B-tree                                                                             |
| Ping count retention                   | Disabled                                                                           |
| Diagnostics / post-warmup analysis     | Enabled                                                                            |

PostgreSQL and the load generator consume resources in addition to the Echo container limits. The recorded comparison does not specify the exact host CPU model, total RAM, Docker VM allocation, storage configuration or PostgreSQL image digest; these should be recorded with future measurements before attempting hardware-to-hardware comparisons. The 16 GB WAL setting is a checkpoint sizing parameter, not a hard disk-space limit.

The single-process result used 10,000 signals, 128 host-native clients, one million seeded history events, 12 application database connections, batch size 32, a 2ms delay, four ingestion workers, WAL compression disabled and 4 GB maximum WAL size. It also used PostgreSQL 19, a one-CPU/512 MiB Echo limit, 15 seconds of warmup and a 60-second measurement. See [Example results](development.md#example-results) for its reproduction command.

### Benchmark topology

The default `make benchmark-throughput` preset runs six Echo containers, one PostgreSQL container and one load-generator container on an isolated Docker network. Only the four ingestion containers receive measured HTTP traffic. The server and background worker remain running as separate processes against the same database.

![High-throughput benchmark topology: a Docker load generator sends pings directly to four ingestion containers; the ingestion, server and background worker containers all use one PostgreSQL database.](/assets/performance-benchmark-topology.svg)

| Container suffix   | Runtime roles                      | Responsibility                                                                                                                                                                                                      |
| ------------------ | ---------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `app-1` to `app-4` | `ingestion`                        | Accept ordinary pings on port 8082, resolve signals, collect bounded batches, persist state and history, and return acknowledgements after commit. Each has its own queue, two ingestion workers and database pool. |
| `app-5`            | `server`                           | Serves the Web UI and REST API on port 8080 and handles administration and resource configuration. It receives no measured ping traffic.                                                                            |
| `app-6`            | `scheduler,dispatcher,maintenance` | Processes monitoring deadlines, claims and sends queued notifications, and performs history retention and housekeeping. These three roles share one process in the benchmark.                                       |
| PostgreSQL         | Shared database                    | Stores signal configuration, runtime state, history and durable notification work. Every Echo container connects directly to this database.                                                                         |
| Load generator     | Benchmark client                   | Runs 1,024 closed-loop HTTP workers, distributes ordinary POST requests directly across the ingestion listeners, reuses connections and records acknowledgements and latency.                                       |

The topology table describes the fastest profile. Every Echo container also exposes its management listener on port 8081. The harness collects metrics from all six Echo processes and verifies that measured pings were committed only by the ingestion containers. There is no reverse proxy or external load balancer in the measured request path.

The background roles are enabled, but the default workload uses healthy signals without receivers, disables ping count retention and sets the general maintenance interval to `8760h`. This is a peak ingestion benchmark, not a measurement of simultaneous notification delivery, sustained retention or production failover.

To increase the number of ingestion containers, override `BENCH_REPLICAS`. The last two Echo containers retain the server and combined background roles, so `BENCH_REPLICAS=8` starts six ingestion containers. The default total application database pool budget stays at 72 connections (nine per process with eight replicas); adjust `BENCH_DB_CONNECTIONS` explicitly when a different budget is required. See [Runtime roles](../administration/deployment.md#runtime-roles) for production deployments, where each background role can also run independently.

## Benchmark methodology

The following describes the current benchmark runner and its verification contract. Historical results retain their recorded revision and settings; implementation details may evolve between revisions.

1. **Prepare an isolated fixture.** Build the current Echo and load-generator binaries, start a disposable PostgreSQL database and the selected Echo processes, run real application migrations, seed healthy signals and their history, refresh planner statistics and wait for the fixture to become ready. The normal ping workload uses unprotected 24-hour interval signals with one hour of grace and no assigned receivers.
2. **Warm up for 15 seconds.** Send ordinary pings using the same HTTP transport that will be used for measurement. The warmup primes persistent connections and exercises the database; successful warmup pings are excluded from the measured count. For the throughput preset, refresh PostgreSQL planner statistics after warmup.
3. **Capture the baseline.** Take per-process metric snapshots and consistent retained/pruned ping history counts, together with database and diagnostic counters, before measured requests begin.
4. **Measure for 60 seconds.** Run 1,024 concurrent closed-loop HTTP workers, each with at most one request in flight. Each worker chooses seeded permanent signal UUIDs uniformly using a fixed pseudorandom seed and cycles through ingestion listeners. The workers send ordinary POST requests directly to Echo over the fixture network, with persistent connections and without application-level retries or redirects.
5. **Drain.** Stop issuing new requests at the measurement deadline and wait for all admitted requests to finish. The actual elapsed duration includes this final drain, rather than assuming every run takes exactly 60 seconds.
6. **Verify and report.** Take final snapshots, compare acknowledgements with committed events, reject invalid measurements and save the verified result as JSON. Fixture creation, image startup, seeding, warmup, post-warmup analysis, boundary snapshot collection and cleanup are outside the measured HTTP traffic window.

### Throughput and latency

A successful ordinary ping requires HTTP status 200 and the exact acknowledgement body `OK\n` (the text `OK` followed by a newline). The client reads the response body, allowing the connection to be reused. Transport errors, unexpected statuses and invalid acknowledgements are failures, not successful pings.

```text
committed pings/sec = verified successful pings / actual elapsed seconds (including drain)
```

The 128 / 5ms / 2-worker profile committed **17,204,687 pings** across three runs. Throughput ranged from 95,298 to 95,710 pings/sec, a spread of 0.43% of the median.

The latency percentiles (p50, p95 and p99) describe successful requests from the load generator initiating the request until the acknowledgement has been read. They include network round-trip time, HTTP handling, ingestion queueing, batch collection and database persistence, and are rounded up to whole milliseconds. A p99 of 27 ms means approximately 99% of successful requests completed within 27 ms, not that every request took 27 ms or that PostgreSQL spent 27 ms per ping. Batch duration is not individual ping latency.

Because each worker waits for a response before sending another ping, this is a closed-loop saturation benchmark, not a fixed-arrival-rate test. Increasing response latency reduces the offered load. The reported throughput must be interpreted alongside concurrency, latency, errors and resource consumption.

### Verification

The runner publishes a successful result only after the following checks pass:

- All measured requests returned the required acknowledgement and at least one ping succeeded.
- Each ingestion listener's successful HTTP acknowledgement count matches the increase in its committed ping metric (`echo_signal_reports_total{kind="ping"}`); every configured load listener must receive traffic. Non-ingestion observers must not commit pings during the test.
- The database's increase in retained ordinary ping events plus cumulative committed maintenance-pruned pings equals the committed count. Seeded and warmup events are excluded by subtracting the initial snapshot. This check assumes an isolated fixture without external writers or manual resource deletions.
- With batching enabled, ingestion batch accounting reconciles with committed pings and contains no failed or rejected pings; available fallback-reason counters reconcile with the aggregate fallback count.
- Required metrics and snapshots are present, counters have not unexpectedly reset and expired-history accounting is consistent where applicable.

The JSON report records the revision, topology, workload settings, successful and failed requests, committed count, measured elapsed time, latency percentiles, per-listener acknowledgements and diagnostics. The throughput preset additionally collects sampled CPU and memory usage, database and WAL growth and PostgreSQL statistics. Resource samples are not exact instantaneous peaks; CPU efficiency in the comparisons below uses the documented CPU measurements. The comparator can compare verified reports with the same workload and resource budget. See [Development](development.md#high-throughput-benchmark) for runner options and report details.

### Local benchmarks versus production latency

The distributed throughput workload bypasses external DNS resolution, TLS handshakes, public network traversal and gateway routing by sending HTTP traffic directly inside the Docker fixture network. It reuses connections across warmup and measurement. An individual production HTTPS ping may therefore take substantially longer than the benchmark's typical response latency, especially when establishing a new connection. That difference does not by itself indicate slower ingestion.

To inspect an individual request, set `PING_URL` to an existing signal's ping URL and run:

```sh
curl --silent --show-error --fail \
  --request POST \
  --output /dev/null \
  --write-out 'DNS: %{time_namelookup}s\nTCP: %{time_connect}s\nTLS: %{time_appconnect}s\nPre-transfer: %{time_pretransfer}s\nTTFB: %{time_starttransfer}s\nTotal: %{time_total}s\n' \
  "$PING_URL"
```

For a secured signal, include `-H "Authorization: Bearer $PING_TOKEN"` with its signal token supplied securely. This sends a real ping and updates monitoring state. Curl timings are cumulative: subtract pre-transfer time from time to first byte to approximate the request/response round trip after connection setup, not pure server processing time. Compare repeated requests over a reused connection and use [Monitoring and metrics](../administration/monitoring.md#ingestion-batch-diagnostics) to distinguish server-side queue waiting and batch processing from network overhead.

## Ingestion architecture

Echo reduces per-ping database overhead without weakening its acknowledgement contract:

- **Durable microbatching.** Bounded collection windows and worker counts combine ordinary pings into shared transactions, amortizing database round trips and commit costs.
- **Set-based persistence.** The current fast path locks signal configurations in canonical order, reads current state, checks execution eligibility in bulk and uses typed-array SQL operations for runtime updates and event inserts.
- **Shared runtime updates.** Eligible duplicate targets within a batch share a state update while retaining one history event per acknowledged ping. Complex or contended reports fall back to synchronous processing.
- **Separate runtime state.** The current schema separates static signal configuration from frequently updated runtime state, reducing the need to rewrite configuration and allowing eligible HOT updates.
- **Independent ingestion replicas.** Each ingestion process has its own bounded queue, workers and database pool. All share PostgreSQL; increasing replica counts does not remove database CPU, WAL or lock contention limits.
- **Background retention and persistent connections.** History cleanup runs separately from ordinary ingestion, and the application and load generator reuse database and HTTP connections respectively.

The benchmark measures these optimizations together. It does not isolate the contribution of each one. See [Durable ingestion batch experiments](development.md#durable-ingestion-batch-experiments) and [Signal configuration and runtime persistence](development.md#signal-configuration-and-runtime-persistence) for implementation details.

## Recommended defaults

The application, Docker Compose and both Kubernetes examples use the same settings. In a distributed deployment, configure ingestion flags on ingestion processes and the scheduler flag on scheduler processes.

| Flag                      | Environment variable          | Default | Rationale                                                                                                                       |
| ------------------------- | ----------------------------- | ------- | ------------------------------------------------------------------------------------------------------------------------------- |
| `--ingestion-batch-size`  | `ECHO__INGESTION_BATCH_SIZE`  | `64`    | Nearly full batches at high load and about 98% of the highest median throughput; smaller transactions than size 128.             |
| `--ingestion-batch-delay` | `ECHO__INGESTION_BATCH_DELAY` | `2ms`   | At size 64, 5ms gained 1.4% throughput. The 2ms default limits collection time for sparse traffic.          |
| `--ingestion-workers`     | `ECHO__INGESTION_WORKERS`     | `2`     | Allows concurrent database batches without requiring four workers per process; one worker is an alternative for CPU efficiency. |
| `--ingestion-queue-size`  | `ECHO__INGESTION_QUEUE_SIZE`  | `4096`  | Bounded waiting requests per process, with room for bursts; rejects overload rather than allowing unlimited growth.             |
| `--scheduler-batch-size`  | `ECHO__SCHEDULER_BATCH_SIZE`  | `256`   | Reduced observed outage processing time by 25% compared with 100, with little change in measured ingestion throughput.          |

Queue capacity was held constant in these benchmarks, not independently optimized. At size 64 it can hold up to 64 full batches of waiting requests, excluding work already collected by workers. A larger queue absorbs longer bursts but can increase waiting time; it does not increase processing capacity. Two workers bound concurrent batch processing, not the total number of database connections used by a process. Pool size and other roles must be considered separately.

Time spent in the queue counts toward the collection window for the first request; a full batch can be processed immediately. Queue waiting, database execution and fallback handling are additional contributors to end-to-end latency. A successful response is returned only after its transaction commits. Setting `--ingestion-batch-size=0` disables microbatching and retains individual synchronous transactions. See [Configuration](../administration/configuration.md#durable-ping-microbatching) for ranges, overload and retry semantics.

These are provisional general-purpose defaults: low-traffic latency, simultaneous recovery and sustained maintenance have not yet been measured in the comparison below.

## Ingestion batch size and delay

Three sweeps tested six profiles in the order shown below. Each of the 18 runs used a fresh database and the same [benchmark environment](#benchmark-environment). All runs completed without failed requests. Each table reports the median of three per-run measurements unless a range is shown. For latency, each percentile is calculated within each run before taking its median across runs.

![Median committed pings per second for six ingestion profiles](/assets/performance-ingestion-throughput.svg)

The teal bar marks the highest median throughput. Profile labels give the maximum batch size, collection delay and worker count per ingestion process. Utilization is the mean batch size divided by the configured maximum.

| Batch / delay / workers | Median pings/sec | Min–max pings/sec | Mean batch | Utilization | p50 / p95 / p99 (ms) |
| ----------------------- | ---------------: | ----------------: | ---------: | ----------: | -------------------: |
| 64 / 2ms / 2            |           93,777 |     93,555–94,679 |      59.21 |       92.5% |         10 / 22 / 31 |
| 64 / 5ms / 2            |           95,091 |     93,417–95,231 |      63.56 |       99.3% |         10 / 20 / 29 |
| 128 / 2ms / 2           |           91,825 |     90,937–92,495 |      60.04 |       46.9% |         10 / 23 / 33 |
| 128 / 5ms / 2           |           95,653 |     95,298–95,710 |     112.16 |       87.6% |         10 / 18 / 27 |
| 128 / 10ms / 2          |           94,663 |     94,106–95,021 |     126.61 |       98.9% |         10 / 18 / 27 |
| 128 / 5ms / 1           |           84,554 |     84,284–85,421 |     123.09 |       96.2% |         12 / 21 / 30 |

With 128 requests per batch and two workers, increasing the delay from 2ms to 5ms raised median throughput by 4.2% and reduced p99 latency from 33ms to 27ms. At 10ms, batches reached 98.9% utilization, but throughput fell by 1.0% compared with 5ms. With only three measurements per profile, small differences may reflect normal run-to-run variation.

### Database and CPU efficiency

![Median committed pings per second per measured Echo and PostgreSQL CPU core](/assets/performance-ingestion-efficiency.svg)

For each run, divide committed pings/sec by the sum of Echo and PostgreSQL CPU cores consumed. Echo cores come from process CPU seconds divided by elapsed seconds. PostgreSQL cores come from container CPU usage divided by its sampling interval. This excludes the load generator and host overhead. The teal bar marks the highest median efficiency.

| Batch / delay / workers | Batch attempts/sec | WAL syncs/sec | PostgreSQL CPU/ping | Combined cores | Pings/sec/core | Mean queue wait |
| ----------------------- | -----------------: | ------------: | ------------------: | -------------: | -------------: | --------------: |
| 64 / 2ms / 2            |              1,580 |         1,677 |             42.7 µs |           7.10 |         13,200 |         4.52 ms |
| 64 / 5ms / 2            |              1,495 |         1,634 |             42.2 µs |           7.12 |         13,349 |         4.43 ms |
| 128 / 2ms / 2           |              1,515 |         1,674 |             41.8 µs |           6.94 |         13,174 |         2.31 ms |
| 128 / 5ms / 2           |                852 |         1,191 |             36.6 µs |           6.59 |         14,505 |         2.57 ms |
| 128 / 10ms / 2          |                748 |         1,075 |             35.1 µs |           6.31 |         15,002 |         3.01 ms |
| 128 / 5ms / 1           |                685 |           875 |             31.9 µs |           5.36 |         15,764 |         5.40 ms |

The suite also samples Docker resource usage. Each CPU column shows the median of the per-run mean percentages, where 100% represents one core. Each memory column shows the median of the per-run sampled peaks. These snapshots can differ from the integrated CPU measurements above.

| Batch / delay / workers | Echo CPU | Echo peak (MiB) | PostgreSQL CPU | PostgreSQL peak (MiB) |
| ----------------------- | -------: | --------------: | -------------: | --------------------: |
| 64 / 2ms / 2            |   323.7% |           194.5 |         419.6% |                 359.1 |
| 64 / 5ms / 2            |   324.7% |           186.8 |         416.2% |                 368.5 |
| 128 / 2ms / 2           |   328.1% |           197.8 |         399.0% |                 352.2 |
| 128 / 5ms / 2           |   323.7% |           189.8 |         366.4% |                 368.6 |
| 128 / 10ms / 2          |   315.3% |           179.9 |         349.8% |                 354.4 |
| 128 / 5ms / 1           |   278.9% |           183.8 |         280.9% |                 354.0 |

| Batch / delay / workers | Database growth/ping | WAL generated/ping | Fallback rate |
| ----------------------- | -------------------: | -----------------: | ------------: |
| 64 / 2ms / 2            |              157.0 B |            631.4 B |        0.333% |
| 64 / 5ms / 2            |              155.8 B |            630.8 B |        0.338% |
| 128 / 2ms / 2           |              158.8 B |            630.0 B |        0.410% |
| 128 / 5ms / 2           |              156.0 B |            628.9 B |        0.438% |
| 128 / 10ms / 2          |              156.7 B |            629.9 B |        0.407% |
| 128 / 5ms / 1           |              163.9 B |            636.0 B |        0.271% |

Batch attempts count collected batches. Fallbacks can issue additional transactions. Queue wait includes collection and time waiting for a worker. WAL bytes measure generated write-ahead log, which can differ from retained disk space.

### Choosing a profile

| Profile | Batch size | Delay | Workers | Tradeoff |
| --- | ---: | ---: | ---: | --- |
| Balanced (default) | 64 | 2ms | 2 | Smaller transactions and a short collection window delivered 98% of the highest median throughput. |
| Maximum throughput | 128 | 5ms | 2 | The highest median was 95,653 committed pings/sec with a 27ms p99. |
| Lower CPU at similar throughput | 128 | 10ms | 2 | At 94,663 pings/sec, this matched the 5ms profile’s p99 while consuming fewer CPU cores. Check latency under light traffic before increasing the delay. |
| Maximum pings per core | 128 | 5ms | 1 | One worker delivered 15,764 pings/sec/core but reduced throughput to 84,554 pings/sec and increased mean queue wait to 5.41ms. |

For example, explicitly configure the high-throughput profile on ingestion-capable processes:

```yaml
ECHO__INGESTION_BATCH_SIZE: "128"
ECHO__INGESTION_BATCH_DELAY: "5ms"
ECHO__INGESTION_WORKERS: "2"
ECHO__INGESTION_QUEUE_SIZE: "4096"
```

These overrides are optional and do not change durability. Use environment overrides or the equivalent command-line flags. Monitor actual batch sizes, queue wait, fallback rate, HTTP latency, database CPU, pool contention and rejected requests; see [Monitoring and metrics](../administration/monitoring.md#ingestion-batch-diagnostics). Increasing the number of replicas does not necessarily improve throughput if it reduces batch utilization or saturates the shared database.

## Scheduler batch size

The scheduler comparison used the earlier revision `19dc9cd` with the same split topology, CPU and memory allocations, history, WAL and database settings. Unlike the ping-only tests, each 180-second run had 100,000 healthy signals receiving pings from 512 concurrent clients and a separate population of 100,000 immediately overdue signals. Ingestion used 64-ping batches, a 2ms delay and two workers. Only one scheduler was active.

![Horizontal bar chart of observed scheduler processing times after admission](/assets/performance-scheduler-batches.svg)

The teal bar highlights the chosen default, 256. Shorter is better. The timing excludes the fixture admission call duration, but may include observation delay and omit any scheduler work that overlaps admission.

| Scheduler batch | Admission | Processing observed | Total completion | Max sampled lag | Effective transitions/sec |
| --------------- | --------- | ------------------- | ---------------- | --------------- | ------------------------- |
| 100             | 4.635s    | 7.374s              | 12.009s          | 11.299s         | 13,561                    |
| 256             | 4.399s    | 5.532s              | 9.930s           | 9.211s          | 18,077                    |
| 512             | 5.191s    | 5.058s              | 10.249s          | 9.512s          | 19,771                    |
| 1024            | 4.473s    | 4.339s              | 8.812s           | 8.103s          | 23,047                    |

| Scheduler batch | Mean scheduler cycle | Concurrent pings/sec | Ingestion p99 |
| --------------- | -------------------- | -------------------- | ------------- |
| 100             | 6.917ms              | 83,591               | 21ms          |
| 256             | 13.303ms             | 82,896               | 21ms          |
| 512             | 23.850ms             | 81,447               | 21ms          |
| 1024            | 39.385ms             | 80,414               | 21ms          |

The 256-signal batch reduced observed post-admission processing from 7.374s to 5.532s (25.0%), with only a 0.8% decrease in measured ingestion throughput. Size 1024 completed the outage fastest but increased mean scheduler cycle duration from 13.303ms at size 256 to 39.385ms. Larger transactions can hold more locks for longer; these runs do not measure recovery pings contending for the same signals. For large outages, consider a higher batch size after measuring recovery latency and database load. Use identical values on scheduler replicas; increasing this limit does not create additional active schedulers.

All four runs completed without scheduler errors, failed ingestions or rejected pings. Effective transitions/sec divides the 100,000-signal fixture count by the observed post-admission duration; it is an approximate rate rather than an exact transaction throughput measurement. Ingestion throughput and percentiles are measured over the entire 180-second window. The outage population has no assigned receivers and receives no recovery pings, so notification delivery and mass recovery remain separate workloads.

## Reproduce and interpret the results

Reproduce the highest measured throughput profile on the current checkout:

```sh
make benchmark-throughput
```

The preset uses the six-process split layout, 100,000 signals, 10 million seeded history events, 1,024 Docker-native clients, 15 seconds of warmup and a 60-second measurement with the 128 / 5ms / 2 ingestion profile and the database settings described above. It verifies committed pings, prints a compact result and writes `test/benchmark/results/throughput.json` by default. This command measures one run. The published median uses three runs of this profile. Allow sufficient disk space for the disposable fixture and keep Docker resource allocation fixed. Use `make benchmark-throughput BENCH_SUMMARY=false` to print the full diagnostics.

The [development reference](development.md#high-throughput-benchmark) documents the preset, while the [example results](development.md#example-results) include the single-process and scheduler reproduction commands.

### Compare ingestion configurations

Run the six profiles in the ingestion table against fresh disposable databases. Each sweep uses the throughput preset and starts with 64 requests, a 2ms collection window and two workers.

```sh
make benchmark-ingestion BENCH_REPEATS=3
```

This reproduces the three sweeps used here (18 measurements). Omit `BENCH_REPEATS` for a single sweep. Workload overrides such as `BENCH_DURATION` apply to every round. The suite controls batch size, delay, workers, output filenames and progress labels. Set `BENCH_INGESTION_QUEUE_SIZE` to at least 128.

The first table compares median committed pings per second against the first profile and shows the range, median of each run’s latency percentiles in milliseconds, and total committed pings. The second table summarizes CPU, peak RAM, mean batch size and fallback percentage. A dash indicates missing data. A failed round stops the suite and prints the partial comparison without selecting a winner.

Each invocation prints a new directory under `BENCH_RESULTS_DIR`. To replay its planned rounds, including checks for missing reports, pass that directory to `make benchmark-summary BENCH_RESULTS_DIR=path/to/ingestion-directory`. To compare existing reports, list filenames or patterns in baseline-first order. Patterns expand alphabetically and overlapping matches count once.

```sh
make benchmark-summary BENCH_REPORTS='delay-64-2ms-2w.json delay-*.json'
```

The summary rejects reports with failed requests, inconsistent commit counts or incompatible recorded workloads, revisions or deployment settings. Keep hardware and unrecorded settings such as WAL tuning fixed. Use `make benchmark-compare BASELINE=before.json CANDIDATE=after.json` for a detailed pairwise comparison.

## Limitations

Neither short throughput runs nor isolated outage tests establish sustainable production capacity. Verify low-concurrency latency, recurring healthy deadline checks, overlapping recovery, notification delivery, sustained retention and completed checkpoints under the expected workload. PostgreSQL and the load generator consume resources beyond the Echo container limits; size the database separately. See [Deployment](../administration/deployment.md#ingestion-tuning) for practical configuration and [PostgreSQL tuning](../administration/deployment.md#postgresql-tuning) for WAL and durability considerations.

The distributed benchmark measures ordinary unauthenticated pings without receivers or concurrent maintenance. It does not establish throughput for secured signals, correlated execution reports, progress updates, notification delivery or long-term retention. For repeatable published results, retain the verified JSON reports and record the host CPU and memory, OS and Docker VM resource allocation, database storage configuration, exact PostgreSQL image version or digest, revision, workload settings and multiple independent runs. Keep changes to durability settings explicit and do not compare asynchronous queue acceptance with committed throughput.
