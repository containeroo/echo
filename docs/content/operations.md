# Operations

Echo persists monitoring and notification work in PostgreSQL. One elected replica runs background workers; all replicas can receive reports and serve the UI. See [Deployment](deployment.md#multiple-replicas) for failover and connection requirements.

## Delivery policy

| Flag                       | Default | Purpose                                                   |
| -------------------------- | ------- | --------------------------------------------------------- |
| `--delivery-workers`       | `4`     | Concurrent queued delivery workers (1–32)                 |
| `--delivery-max-attempts`  | `3`     | Attempts per delivery budget, including the first (1–100) |
| `--retry-initial-delay`    | `10s`   | First retry delay                                         |
| `--retry-max-delay`        | `5m`    | Maximum exponential delay                                 |

Retry delays must be between 1s and 24h, with the maximum at least the initial delay. Flags also accept corresponding `ECHO__` environment variables. Use identical settings on every replica.

## Delivery concurrency and diagnostics

Only the elected replica runs the delivery pool. `--delivery-workers` (`ECHO__DELIVERY_WORKERS`) selects up to 32 concurrent sends, default 4. The effective count is capped at the pool size minus two connections (with a minimum of one); Echo logs the requested and effective counts when it reduces concurrency. Configure `--database-max-conns` accordingly. Each worker holds a PostgreSQL transaction open during its send; concurrency improves throughput across unrelated receivers. Pending events for one receiver are processed in event-ID order; a delayed retry blocks later events for that receiver. A committed change wakes all delivery workers, while contention uses the existing brief retry delay. The schedule and maintenance loops remain independent. A small connection pool can still cause contention with HTTP operations.

The worker logs leadership acquisition/release, operation names, safe database error classifications (SQLSTATE where available), and delivery failure metadata including the stable delivery ID, receiver ID, signal ID and attempt number. Raw provider errors, response bodies and resolved credential values are not logged by queued delivery workers. An interrupted or uncommitted send can be repeated after recovery; a receiver must deduplicate using the stable idempotency key if exactly-once effects matter.

## Management listener

See [Monitoring and metrics](monitoring.md#management-listener) for health checks and Prometheus instrumentation.

## Access logging

See [Monitoring and metrics](monitoring.md#access-logging).

## Maintenance

See [Maintenance](maintenance.md) for retention, pruning and database optimization.

## Resource tables

See [History and availability](history.md#resource-tables) for table pagination.

## Operational history

See [History and availability](history.md) for timeline filters and manual retries.

## Troubleshooting

See [Troubleshooting](troubleshooting.md) for common operational problems.
