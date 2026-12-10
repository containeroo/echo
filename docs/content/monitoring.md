# Monitoring and metrics

## Management listener

| Endpoint   | Purpose                     |
| ---------- | --------------------------- |
| `/healthz` | Liveness                    |
| `/readyz`  | Readiness                   |
| `/metrics` | Optional Prometheus metrics |

Enable Prometheus instrumentation with `--metrics` or `ECHO__METRICS=true`. By default metrics are disabled and `/metrics` returns HTTP 404. Health and readiness remain available. Local development and the Kubernetes example enable metrics; the Compose example accepts `ECHO__METRICS=true` in its environment (the management port remains internal). Scrape the management listener, never the application listener. The route prefix applies only to application routes.

Echo owns a private Prometheus registry, including Go runtime and process collectors, plus these application metrics:

| Metric                               | Type      | Meaning / labels                                                                            |
| ------------------------------------ | --------- | ------------------------------------------------------------------------------------------- |
| `echo_build_info`                    | Gauge     | Build version (`version`), always 1                                                         |
| `echo_http_requests_total`           | Counter   | Completed application requests (`method`, `route`, `code`)                                  |
| `echo_http_request_duration_seconds` | Histogram | Application request duration (`method`, `route`)                                            |
| `echo_signal_reports_total`          | Counter   | Accepted committed reports (`kind`: `start`, `ping`, `fail`, `heartbeat` or `progress`), including repeated explicit failures |
| `echo_notification_attempts_total`   | Counter   | Completed sender calls (`kind`, `source`, `outcome`)                                        |
| `echo_notification_duration_seconds` | Histogram | Sender call latency (`kind`, `source`)                                                      |
| `echo_worker_leader`                 | Gauge     | 1 during this replica's elected worker session, otherwise 0                                 |
| `echo_signals`                       | Gauge     | Total persisted signals                                                                     |
| `echo_alerting`                      | Gauge     | Signals in the persisted alerting state                                                     |
| `echo_pending_deliveries`            | Gauge     | All pending notification deliveries, including those waiting for retry                      |

HTTP route labels use registered application-relative patterns, not raw request paths. Unmatched routes and arbitrary methods use bounded fallback labels. Signal IDs, aliases, receiver names, group names, credentials and error strings are never used as labels. Notification kinds are `webhook`, `email`, or `unknown`; outcomes are `success` or `error`. Manual test sends (`source="test"`) are separated from queued notification sends (`source="queued"`). Sender metrics measure actual sender invocations; failures before invoking the sender (such as secret resolution failures) are not counted. A successful send does not guarantee the subsequent database acknowledgement committed.

Counters and histograms are process-local and reset on restart. The three database gauges are queried together on each scrape with a bounded timeout; a query failure returns HTTP 500 rather than returning misleading zero counts. All replicas sharing a database expose the same database gauges, so use `max` instead of `sum` when aggregating those gauges. The worker leadership gauge is not a readiness probe; a healthy follower can report zero.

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

The example PrometheusRule alerts if pending deliveries remain above zero for five minutes.

## Access logging

Enable structured application request logs with `--access-log` or `ECHO__ACCESS_LOG=true`. Local development (`make run` and `make serve`) enables access logging automatically. Production access logging is opt-in.

Each completed application request emits `event=request_complete` with its HTTP method, application-relative path, response status, duration, and error reference when present. Query strings, request bodies, cookies and authorization headers are not included. Management requests (`/healthz`, `/readyz`, `/metrics`) do not emit access logs. Ping paths include their UUID or custom alias; treat access logs as sensitive and restrict access to them, particularly for signals without bearer authentication.
