# Monitoring and metrics

## Management listener

| Endpoint   | Purpose                     |
| ---------- | --------------------------- |
| `/healthz` | Liveness                    |
| `/readyz`  | Readiness                   |
| `/metrics` | Optional Prometheus metrics |

Enable Prometheus instrumentation with `--metrics` or `ECHO__METRICS=true`. By default metrics are disabled and `/metrics` returns HTTP 404. Health and readiness remain available. Local development and the Kubernetes example enable metrics; the Compose example accepts `ECHO__METRICS=true` in its environment (the management port remains internal). Scrape the management listener, never the application listener. The route prefix applies to application and ingestion routes.

### Role-specific readiness

Every enabled role must be ready for `/readyz` to return HTTP 204. When any check fails the endpoint returns HTTP 503 without exposing internal error messages. `/healthz` continues to report process liveness independently of PostgreSQL.

| Role        | Additional readiness requirement                                                                                                   |
| ----------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| Server      | Startup completed and PostgreSQL responds.                                                                                         |
| Ingestion   | Startup completed (including configured batching) and PostgreSQL responds.                                                         |
| Scheduler   | A successful standby election, or an elected session with a successful deadline-processing cycle.                                  |
| Dispatcher  | An active notification subscription and at least one delivery worker with a successful durable queue operation.                    |
| Maintenance | A successful housekeeping deadline read when idle, completed run, or confirmation that another replica holds the maintenance lock. |

All roles require a successful PostgreSQL pool ping. Worker availability is updated after durable operations and cleared when sessions or workers stop; idle workers periodically recheck their storage. A failed remote notification is not a readiness failure if the outcome can be persisted. Queue backlog, scheduler lag and maintenance duration are operational metrics rather than readiness thresholds. A combined process must satisfy every configured role; separate processes are evaluated independently.

Echo owns a private Prometheus registry, including Go runtime and process collectors, plus these application metrics:

| Metric                                 | Type      | Meaning / labels                                                                                                              |
| -------------------------------------- | --------- | ----------------------------------------------------------------------------------------------------------------------------- |
| `echo_build_info`                      | Gauge     | Build version (`version`), always 1                                                                                           |
| `echo_http_requests_total`             | Counter   | Completed application requests (`method`, `route`, `code`)                                                                    |
| `echo_http_request_duration_seconds`   | Histogram | Application request duration (`method`, `route`)                                                                              |
| `echo_signal_reports_total`            | Counter   | Accepted committed reports (`kind`: `start`, `ping`, `fail`, `heartbeat` or `progress`), including repeated explicit failures |
| `echo_notification_attempts_total`     | Counter   | Completed sender calls (`kind`, `source`, `outcome`)                                                                          |
| `echo_notification_duration_seconds`   | Histogram | Sender call latency (`kind`, `source`)                                                                                        |
| `echo_worker_leader`                   | Gauge     | 1 while this replica holds scheduler leadership, otherwise 0                                                                  |
| `echo_signals`                         | Gauge     | Total persisted signals                                                                                                       |
| `echo_alerting`                        | Gauge     | Signals in the persisted alerting state                                                                                       |
| `echo_pending_deliveries`              | Gauge     | All queued deliveries, including active leases and delayed retries                                                            |
| `echo_inflight_deliveries`             | Gauge     | Queue entries with an unexpired lease                                                                                         |
| `echo_expired_delivery_leases`         | Gauge     | Queue entries with an expired, unrecovered lease                                                                              |
| `echo_delivery_queue_age_seconds`      | Gauge     | Age of the oldest pending delivery since its original admission (zero when empty)                                             |
| `echo_scheduler_lag_seconds`           | Gauge     | Age of the oldest overdue monitoring deadline (zero when none is overdue)                                                     |
| `echo_delivery_lease_recoveries_total` | Counter   | Committed claims replacing expired leases                                                                                     |
| `echo_delivery_outcomes_total`         | Counter   | Committed queued attempts (`status`: `delivered`, `retrying`, `exhausted`)                                                    |
| `echo_retained_delivery_outcomes`      | Gauge     | Retained terminal delivery records (`status`: `delivered`, `exhausted`, `cancelled`)                                          |

### Ingestion batch diagnostics

When durable ping batching is enabled, ingestion roles expose `echo_ingestion_fallback_pings_total` and `echo_ingestion_fallback_reasons_total{reason}`. The latter attributes each synchronous fallback to exactly one initial routing decision; it is not an error counter. The six bounded reason labels are initialized to zero at startup. No addresses, credentials, signal IDs or error strings appear in labels.

| Reason               | Meaning                                                                                                           |
| -------------------- | ----------------------------------------------------------------------------------------------------------------- |
| `target_unavailable` | No locked snapshot was returned: a contended row was skipped, an address did not resolve, or the mapping changed. |
| `duplicate_target`   | Former routing reason, retained at zero for comparisons; ordinary duplicate reports now share a runtime update.   |
| `execution`          | The execution eligibility check required the full report path.                                                    |
| `lifecycle`          | A pause, outage or overdue deadline required the full lifecycle path.                                             |
| `ambiguous_address`  | An inconsistent address mapping required individual resolution.                                                   |
| `rollback`           | A failed batch statement was confirmed rolled back and requests were retried individually.                        |

A failed or unauthorized synchronous fallback is still counted as a fallback and also as a processing failure. A transaction with an uncertain commit is never retried. The counters are recorded when a batch finishes, including its fallbacks, so scrape-time totals can briefly differ while counters are being updated. A benchmark compares drained measurement boundaries. `target_unavailable` intentionally does not add another lookup to distinguish an unknown address from lock contention; in a fixture with stable known addresses it is a useful contention indicator.

```promql
sum by (reason) (rate(echo_ingestion_fallback_reasons_total[5m]))
```

### Connection pool and scheduler

| Metric                                           | Type      | Meaning                                                                                       |
| ------------------------------------------------ | --------- | --------------------------------------------------------------------------------------------- |
| `echo_db_pool_connections`                       | Gauge     | Pool connections (`state`: `acquired`, `idle`, `constructing`)                                |
| `echo_db_pool_max_connections`                   | Gauge     | Configured pool limit                                                                         |
| `echo_db_pool_acquires_total`                    | Counter   | Successful connection acquisitions                                                            |
| `echo_db_pool_acquire_duration_seconds_total`    | Counter   | Cumulative successful acquisition time                                                        |
| `echo_db_pool_empty_acquires_total`              | Counter   | Successful acquisitions encountering an empty pool                                            |
| `echo_db_pool_empty_acquire_wait_seconds_total`  | Counter   | Cumulative wait of successful empty-pool acquisitions                                         |
| `echo_db_pool_canceled_acquires_total`           | Counter   | Canceled acquisitions                                                                         |
| `echo_scheduler_cycles_total`                    | Counter   | Completed scheduler cycles (`outcome`: `success`, `error`)                                    |
| `echo_scheduler_cycle_duration_seconds`          | Histogram | Scheduler cycle time, excluding sleep                                                         |
| `echo_scheduler_wakeups_total`                   | Counter   | Consumed wakeups (`reason`: `notification`, `deadline`, `retry`, `fallback`)                  |
| `echo_scheduler_process_duration_seconds`        | Histogram | Deadline processing transaction duration                                                      |
| `echo_scheduler_deadline_query_duration_seconds` | Histogram | Next-deadline lookup duration                                                                 |
| `echo_scheduler_processed_signals_total`         | Counter   | Signals processed in committed scheduler transactions (including runtime and pause deadlines) |

Pool statistics come from a single local pgxpool snapshot without acquiring a connection. Dedicated PostgreSQL scheduler and dispatcher LISTEN sessions are outside this pool. Scheduler metrics are process-local and exclude notification delivery and scrape-only queries. Notifications are coalesced before consumption; the initial scheduler cycle is not a wakeup. Failed cycles are counted, but rolled-back deadline processing does not increase the processed signal counter. A signal can be processed again for a subsequent deadline.

```promql
sum(rate(echo_db_pool_empty_acquires_total[5m])) / sum(rate(echo_db_pool_acquires_total[5m]))
```

```promql
sum(rate(echo_scheduler_cycle_duration_seconds_sum[5m])) / sum(rate(echo_scheduler_cycle_duration_seconds_count[5m]))
```

HTTP route labels use registered application-relative patterns, not raw request paths. Unmatched routes and arbitrary methods use bounded fallback labels. Signal IDs, aliases, receiver names, group names, credentials and error strings are never used as labels. Notification kinds are `webhook`, `email`, or `unknown`; outcomes are `success` or `error`. Manual test sends (`source="test"`) are separated from queued notification sends (`source="queued"`). Sender metrics measure actual sender invocations; failures before invoking the sender (such as secret resolution failures) are not counted. A successful send does not guarantee the subsequent database acknowledgement committed.

Delivery outcome counters include preparation failures (such as unavailable credentials) when the retry or exhaustion is committed. Stale acknowledgements, interrupted attempts, failed storage transactions and manual receiver tests do not increment these counters. Lease recovery is counted when a replacement lease commits, not when it expires. Cancellations can happen in any resource mutation, independently of the delivery worker. They are exposed through the retained terminal outcome gauge instead of an attempt counter. The retained gauge is not a lifetime counter: retention, resource deletion and manual retries can decrease it.

Queue age includes time spent waiting for retries and active leases, and retains the original admission timestamp after a manual retry. In-flight counts describe valid persisted leases, not necessarily live network requests; an interrupted send may retain its lease until expiry. Scheduler lag uses the same deadline query as the scheduler, covering missed schedules, execution warning and failure deadlines, and timed pause expiry. It measures current outstanding lag rather than historical processing latency. It is visible on followers even when no worker is elected.

Counters and histograms are process-local and reset on restart. All database-backed gauges are queried together on each scrape using a consistent statement with a three-second timeout; a query failure returns HTTP 500 rather than returning misleading zero values. All replicas sharing a database expose the same database gauges, so use `max` instead of `sum` when aggregating those gauges. Use `sum` of `rate` or `increase` for process-local counters. Filter or group by deployment labels when monitoring multiple independent Echo databases. The worker leadership gauge is not a readiness probe; a healthy follower can report zero.

Example PromQL:

```promql
sum(rate(echo_signal_reports_total{kind="ping"}[5m]))
```

```promql
sum(rate(echo_notification_attempts_total{source="queued",outcome="error"}[5m]))
```

```promql
max(echo_pending_deliveries)
```

```promql
max(echo_delivery_queue_age_seconds)
```

```promql
max(echo_scheduler_lag_seconds)
```

```promql
sum(increase(echo_delivery_outcomes_total{status="exhausted"}[10m]))
```

```promql
sum(increase(echo_delivery_lease_recoveries_total[10m]))
```

```promql
max(echo_retained_delivery_outcomes{status="cancelled"})
```

The example PrometheusRule alerts on queue age above five minutes for one minute, exhausted retry budgets in the last ten minutes, scheduler lag above 30 seconds for two minutes, and expired leases remaining in the queue for two minutes. These are example thresholds; adapt them to your retry policy, expected traffic and scrape interval. The rules group by `namespace` and `job`; adjust those labels to distinguish independent Echo installations. A delayed retry is not necessarily a fault, and a recovered lease may indicate an ordinary restart.

## Access logging

Enable structured application request logs with `--access-log` or `ECHO__ACCESS_LOG=true`. Local development (`make run` and `make serve`) enables access logging automatically. Production access logging is opt-in.

Each completed application request emits `event=request_complete` with its HTTP method, application-relative path, response status, duration, and error reference when present. Query strings, request bodies, cookies and authorization headers are not included. Management requests (`/healthz`, `/readyz`, `/metrics`) do not emit access logs. Ping paths include their UUID or custom alias; treat access logs as sensitive and restrict access to them, particularly for signals without bearer authentication.

## Maintenance

| Metric                                    | Type      | Meaning / labels                                                             |
| ----------------------------------------- | --------- | ---------------------------------------------------------------------------- |
| `echo_maintenance_pending_sweeps`         | Gauge     | Unfinished sweeps on the last observed pass by `schedule` (general or pings) |
| `echo_maintenance_cycles_total`           | Counter   | Due passes by `outcome` (`success`, `deferred`, `error`)                     |
| `echo_maintenance_cycle_duration_seconds` | Histogram | Pass duration, including yields and final status persistence                 |
| `echo_maintenance_batches_total`          | Counter   | Batch attempts by `category` and `outcome`                                   |
| `echo_maintenance_batch_duration_seconds` | Histogram | Batch selection, deletion and commit duration by `category`                  |
| `echo_maintenance_deleted_rows_total`     | Counter   | Committed primary deletions by `category`                                    |

Categories are `deliveries`, `events` (count-based), `runs`, `pauses`, `sessions` and `pings` (count-based). Only maintenance-role processes register these collectors. Batch durations exclude deliberate inter-batch yields; cycle durations exclude connection setup and election. Deferred passes include unfinished work; deferred batches indicate transient SQL contention or deadlines. Busy standbys and no-op schedule checks are not counted as passes. Metrics reset when a process restarts; the persisted `pruned_ping_events` counter is authoritative for benchmark accounting. The `events` category may include ordinary ping deletions due to age as well as other event kinds.

## System dashboard

Enable `ECHO__SYSTEM_DASHBOARD=true` on server-role instances with `ECHO__METRICS=true`. Administrators can open Administration → System and explicitly request a snapshot. Opening the page does not collect metrics. There is no automatic polling, persistent history, or instance registration.

![System snapshot with instance and shared database metrics](/assets/screenshots/system.png)

Set `ECHO__SYSTEM_TARGETS=echo-management.echo.svc.cluster.local:8081` for Kubernetes, or a comma-separated list of trusted management host:port addresses for other deployments. Without targets the local registry is inspected directly. The supplied Kubernetes examples use a headless Service; allow server pods to reach management port 8081 and DNS, and do not expose management endpoints publicly. Metrics must be enabled on each target. DNS discovery is repeated on refresh, with a limit of 64 addresses and four concurrent requests. Unreachable instances are shown separately; discovery failures can make the list incomplete.

`/metrics?scope=instance` gathers only process-local collectors. `/metrics?scope=database` gathers only shared database collectors. Unqualified `/metrics` retains its original behavior. The dashboard queries shared database statistics once per refresh, with a three-second database timeout and five-second collection deadline. Each server caches completed snapshots for ten seconds and admits one refresh at a time. Caches are not shared across replicas. Values are cumulative counters or point-in-time gauges, not instantaneous rates.

The dashboard adds no ingestion instrumentation or background work; a manual refresh still consumes resources. Use Prometheus for continuous monitoring and historical rates.
