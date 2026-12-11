# Monitoring and metrics

## Management listener

| Endpoint   | Purpose                     |
| ---------- | --------------------------- |
| `/healthz` | Liveness                    |
| `/readyz`  | Readiness                   |
| `/metrics` | Optional Prometheus metrics |

Enable Prometheus instrumentation with `--metrics` or `ECHO__METRICS=true`. By default metrics are disabled and `/metrics` returns HTTP 404. Health and readiness remain available. Local development and the Kubernetes example enable metrics; the Compose example accepts `ECHO__METRICS=true` in its environment (the management port remains internal). Scrape the management listener, never the application listener. The route prefix applies only to application routes.

Echo owns a private Prometheus registry, including Go runtime and process collectors, plus these application metrics:

| Metric                                 | Type      | Meaning / labels                                                                                                              |
| -------------------------------------- | --------- | ----------------------------------------------------------------------------------------------------------------------------- |
| `echo_build_info`                      | Gauge     | Build version (`version`), always 1                                                                                           |
| `echo_http_requests_total`             | Counter   | Completed application requests (`method`, `route`, `code`)                                                                    |
| `echo_http_request_duration_seconds`   | Histogram | Application request duration (`method`, `route`)                                                                              |
| `echo_signal_reports_total`            | Counter   | Accepted committed reports (`kind`: `start`, `ping`, `fail`, `heartbeat` or `progress`), including repeated explicit failures |
| `echo_notification_attempts_total`     | Counter   | Completed sender calls (`kind`, `source`, `outcome`)                                                                          |
| `echo_notification_duration_seconds`   | Histogram | Sender call latency (`kind`, `source`)                                                                                        |
| `echo_worker_leader`                   | Gauge     | 1 during this replica's elected worker session, otherwise 0                                                                   |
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
