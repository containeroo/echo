# Performance

Echo uses bounded, durable PostgreSQL transactions for ordinary ping ingestion and set-based deadline processing with a single elected scheduler. The defaults prioritize useful throughput, short collection delays, limited concurrent database work and predictable transaction sizes rather than the highest result in a single synthetic benchmark.

## Recommended defaults

The application, Docker Compose and both Kubernetes examples use the same settings. In a distributed deployment, configure ingestion flags on ingestion processes and the scheduler flag on scheduler processes.

| Flag                      | Environment variable          | Default | Rationale                                                                                                                       |
| ------------------------- | ----------------------------- | ------- | ------------------------------------------------------------------------------------------------------------------------------- |
| `--ingestion-batch-size`  | `ECHO__INGESTION_BATCH_SIZE`  | `64`    | Nearly full batches at high load and about 98% of the measured peak throughput; smaller transactions than size 128.             |
| `--ingestion-batch-delay` | `ECHO__INGESTION_BATCH_DELAY` | `2ms`   | A longer delay gave no meaningful throughput gain at size 64; shorter collection limits waiting for isolated requests.          |
| `--ingestion-workers`     | `ECHO__INGESTION_WORKERS`     | `2`     | Allows concurrent database batches without requiring four workers per process; one worker is an alternative for CPU efficiency. |
| `--ingestion-queue-size`  | `ECHO__INGESTION_QUEUE_SIZE`  | `4096`  | Bounded waiting requests per process, with room for bursts; rejects overload rather than allowing unlimited growth.             |
| `--scheduler-batch-size`  | `ECHO__SCHEDULER_BATCH_SIZE`  | `256`   | Reduced observed outage processing time by 25% compared with 100, with little change in measured ingestion throughput.          |

Queue capacity was held constant in these benchmarks, not independently optimized. At size 64 it can hold up to 64 full batches of waiting requests, excluding work already collected by workers. A larger queue absorbs longer bursts but can increase waiting time; it does not increase processing capacity. Two workers bound concurrent batch processing, not the total number of database connections used by a process. Pool size and other roles must be considered separately.

Echo shortens the collection window under sparse traffic and counts time already queued against that window. Full batches proceed immediately. Busy workers, database execution and fallback handling can increase end-to-end latency. A successful response is returned only after its transaction commits. Setting `--ingestion-batch-size=0` disables microbatching and retains individual synchronous transactions. See [Configuration](../administration/configuration.md#durable-ping-microbatching) for ranges, overload and retry semantics.

These are provisional general-purpose defaults: low-traffic latency, simultaneous recovery and sustained maintenance have not yet been measured in the comparison below.

## Ingestion batch size and delay

The six runs below used the same revision (`19dc9cdf5b2442047885f958603c3d260a2e9f54`) and local Linux ARM64 Docker load generator on the same host. PostgreSQL 19, four ingestion processes, one server process and one combined worker process shared a database with a 72-connection pool budget (12 per Echo process, excluding dedicated listener connections). Each Echo process was limited to one CPU and 512 MiB of memory. The workload used 100,000 healthy interval signals, 100 seeded history events per signal, 1,024 concurrent clients, a 15-second warmup and a 60-second measurement. WAL compression was LZ4, maximum WAL size 16 GB, event age index B-tree, ping count retention disabled, and diagnostics and post-warmup analysis enabled. Scheduler batch size was 100 and ingestion queue size 4096 for all six runs.

![Horizontal bar chart of measured ingestion throughput for six batch profiles](/assets/performance-ingestion-throughput.svg)

Profiles are labelled maximum batch size / collection delay / workers per ingestion process. The teal bar identifies the highest observed throughput, not the default. All values are from individual runs, not averages across repeated experiments.

| Batch size | Delay | Workers | Pings/sec | Mean batch | Utilization | p50 / p95 / p99 |
| ---------- | ----- | ------- | --------- | ---------- | ----------- | --------------- |
| 64         | 2ms   | 2       | 89,240    | 62.92      | 98.3%       | 11 / 22 / 32ms  |
| 64         | 5ms   | 2       | 89,218    | 63.91      | 99.9%       | 11 / 21 / 32ms  |
| 128        | 2ms   | 2       | 88,901    | 96.31      | 75.2%       | 11 / 21 / 31ms  |
| 128        | 5ms   | 2       | 90,939    | 117.21     | 91.6%       | 11 / 19 / 28ms  |
| 128        | 10ms  | 2       | 86,748    | 124.52     | 97.3%       | 11 / 21 / 30ms  |
| 128        | 5ms   | 1       | 81,909    | 127.86     | 99.9%       | 12 / 21 / 31ms  |

At size 64, moving from 2ms to 5ms increased mean batch utilization from 98.3% to 99.9%, but throughput was effectively unchanged (89,240 versus 89,218 pings/sec). At size 128 and two workers, 5ms increased mean batch size from 96.31 to 117.21, reduced the observed batch rate by 15.9%, and raised throughput by 2.3%. Tail latency improved from 31ms to 28ms despite the longer collection limit. Raising the delay to 10ms filled batches further but reduced throughput relative to 5ms. More complete batches do not necessarily mean more requests per second: this closed-loop load generator sends its next request after receiving a response, so extra waiting can reduce the offered rate.

### Database and CPU efficiency

![Horizontal bar chart of pings per second per measured application and PostgreSQL CPU core](/assets/performance-ingestion-efficiency.svg)

CPU efficiency is calculated as pings/sec divided by the sum of Echo process CPU seconds/sec and PostgreSQL integrated CPU percentage divided by 100. It excludes load generation and OS overhead, and measures consumed CPU rather than allocated CPU. The teal bar identifies the most efficient measured profile.

| Batch / delay / workers | Batch attempts/sec | WAL syncs/sec | PostgreSQL CPU/ping | Echo + PostgreSQL cores | Pings/sec/core | Mean queue wait |
| ----------------------- | ------------------ | ------------- | ------------------- | ----------------------- | -------------- | --------------- |
| 64 / 2ms / 2            | 1,418              | 1,549         | 44.8µs              | 6.98                    | 12,787         | 5.15ms          |
| 64 / 5ms / 2            | 1,396              | 1,503         | 44.5µs              | 6.94                    | 12,860         | 5.21ms          |
| 128 / 2ms / 2           | 923                | 1,221         | 41.7µs              | 6.67                    | 13,336         | 2.83ms          |
| 128 / 5ms / 2           | 776                | 1,110         | 38.2µs              | 6.40                    | 14,211         | 3.02ms          |
| 128 / 10ms / 2          | 697                | 971           | 36.0µs              | 5.91                    | 14,670         | 3.65ms          |
| 128 / 5ms / 1           | 641                | 823           | 32.1µs              | 5.19                    | 15,780         | 5.79ms          |

| Batch / delay / workers | Database growth/ping | WAL generated/ping | Fallback rate |
| ----------------------- | -------------------- | ------------------ | ------------- |
| 64 / 2ms / 2            | 161.1 B              | 639.5 B            | 0.327%        |
| 64 / 5ms / 2            | 160.5 B              | 639.3 B            | 0.323%        |
| 128 / 2ms / 2           | 159.2 B              | 635.2 B            | 0.443%        |
| 128 / 5ms / 2           | 158.5 B              | 635.6 B            | 0.439%        |
| 128 / 10ms / 2          | 162.5 B              | 638.7 B            | 0.382%        |
| 128 / 5ms / 1           | 166.0 B              | 643.5 B            | 0.265%        |

The batch attempt rate counts collected batches; synchronous fallbacks can issue additional transactions. Queue wait includes collection and any time waiting for a worker. WAL bytes describe generated write-ahead log, not retained disk space. Fallbacks in these runs were attributed to unavailable targets, not confirmed transaction rollbacks. All six runs reported zero failed ingestions, rejected pings, rollback fallbacks, empty-pool acquisitions and PostgreSQL throttling. There were no active scheduler transitions, maintenance passes or completed checkpoints.

### Choosing a profile

| Profile            | Batch size | Delay | Workers | Use when                                                                                            |
| ------------------ | ---------- | ----- | ------- | --------------------------------------------------------------------------------------------------- |
| Balanced (default) | 64         | 2ms   | 2       | General-purpose deployments; shorter collection window and smaller transactions.                    |
| High throughput    | 128        | 5ms   | 2       | Sustained traffic can fill larger batches and the database has sufficient capacity.                 |
| CPU efficiency     | 128        | 5ms   | 1       | Lower peak throughput is acceptable in exchange for fewer concurrent batches and less database CPU. |

The high-throughput profile achieved 90,939 pings/sec and p99 latency of 28ms. The one-worker profile retained about 90% of that throughput with about 81% of the consumed Echo and PostgreSQL CPU, but increased mean queue waiting from 3.02ms to 5.79ms. The balanced default achieved approximately 98% of peak throughput in this comparison. A 10ms delay is not the general default because the 5ms profile was faster and lower-latency traffic has not yet been validated.

For example, explicitly configure the high-throughput profile on ingestion-capable processes:

```yaml
ECHO__INGESTION_BATCH_SIZE: "128"
ECHO__INGESTION_BATCH_DELAY: "5ms"
ECHO__INGESTION_WORKERS: "2"
ECHO__INGESTION_QUEUE_SIZE: "4096"
```

These overrides are optional and do not change durability. Use environment overrides or the equivalent command-line flags. Monitor actual batch sizes, queue wait, fallback rate, HTTP latency, database CPU, pool contention and rejected requests; see [Monitoring and metrics](../administration/monitoring.md#ingestion-batch-diagnostics). Increasing the number of replicas does not necessarily improve throughput if it reduces batch utilization or saturates the shared database.

## Scheduler batch size

The scheduler comparison used the same revision and split topology, CPU and memory allocations, history, WAL and database settings. Unlike the ping-only tests, each 180-second run had 100,000 healthy signals receiving pings from 512 concurrent clients and a separate population of 100,000 immediately overdue signals. Ingestion used 64-ping batches, a 2ms delay and two workers. Only one scheduler was active.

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

The preset uses the six-process split layout, 100,000 signals, 10 million seeded history events, 1,024 Docker-native clients, 15 seconds of warmup and a 60-second measurement with the 128 / 5ms / 2 ingestion profile and the database settings described above. It verifies committed pings, prints a compact result and writes `test/benchmark/results/throughput.json` by default. The historical 90,939 pings/sec result is a reference measurement, not a guaranteed result. Allow sufficient disk space for the disposable fixture and keep Docker resource allocation fixed. Use `make benchmark-throughput BENCH_SUMMARY=false` to print the full diagnostics.

The [development reference](development.md#high-throughput-benchmark) documents the preset, while the [example results](development.md#example-results) include the single-process and scheduler reproduction commands. To repeat the delay experiment on the current checkout, run these six profiles sequentially against fresh disposable databases:

```sh
round=0
for profile in 64:2ms:2 64:5ms:2 128:2ms:2 128:5ms:2 128:10ms:2 128:5ms:1; do
  IFS=: read -r batch delay workers <<EOF
$profile
EOF
  round=$((round + 1))
  make benchmark-throughput \
    BENCH_ROUND="$round/6" \
    BENCH_INGESTION_BATCH_SIZE="$batch" \
    BENCH_INGESTION_BATCH_DELAY="$delay" \
    BENCH_INGESTION_WORKERS="$workers" \
    BENCH_OUTPUT="delay-${batch}-${delay}-${workers}w.json" || break
done
```

Compare the measured profiles using the benchmark comparator:

```sh
make benchmark-compare \
  BASELINE=delay-64-2ms-2w.json \
  CANDIDATE=delay-64-5ms-2w.json
```

```sh
make benchmark-compare \
  BASELINE=delay-128-2ms-2w.json \
  CANDIDATE=delay-128-5ms-2w.json
```

```sh
make benchmark-compare \
  BASELINE=delay-64-2ms-2w.json \
  CANDIDATE=delay-128-5ms-2w.json
```

```sh
make benchmark-compare \
  BASELINE=delay-128-5ms-2w.json \
  CANDIDATE=delay-128-5ms-1w.json
```

The shared workload settings are defined in the throughput preset; each run overrides only the ingestion profile and report name. Record the revision and preset settings so future changes do not silently invalidate comparisons. Repeat on the same hardware and revision, compare multiple runs, and avoid simultaneous benchmarks. The small throughput differences can be affected by normal run-to-run variation. Neither short throughput runs nor isolated outage tests establish sustainable production capacity. Verify low-concurrency latency, recurring healthy deadline checks, overlapping recovery, notification delivery, sustained retention and completed checkpoints under the expected workload. PostgreSQL and the load generator consume resources beyond the Echo container limits; size the database separately. See [Deployment](../administration/deployment.md#ingestion-tuning) for practical configuration and [PostgreSQL tuning](../administration/deployment.md#postgresql-tuning) for WAL and durability considerations.
