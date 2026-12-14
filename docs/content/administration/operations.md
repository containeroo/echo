# Operations

Echo persists monitoring and notification work in PostgreSQL. One elected scheduler processes deadlines; dispatcher replicas share notification work and maintenance instances coordinate using a database lock. See [Deployment](deployment.md#multiple-replicas) for failover and connection requirements.

## Scheduler processing

The elected scheduler locks at most 256 distinct due signals per transaction by default (configurable with [`--scheduler-batch-size`](configuration.md#scheduler)) in canonical ID order and reads their current state after acquiring those locks. Ordinary unpaused signals without running executions use set-based writes for missing transitions, complete event snapshots and eligible notification queue entries. Healthy early schedule checks are advanced without creating events. Active executions and pauses retain individual lifecycle processing so deadline precedence and resumption semantics are preserved. State changes, event history and notification admission commit atomically; a failed batch leaves its deadlines eligible for retry. Notification sending remains independent of scheduler processing.

## Delivery policy

| Flag                      | Default | Purpose                                                   |
| ------------------------- | ------- | --------------------------------------------------------- |
| `--delivery-workers`      | `4`     | Concurrent queued delivery workers (1–32)                 |
| `--delivery-max-attempts` | `3`     | Attempts per delivery budget, including the first (1–100) |
| `--retry-initial-delay`   | `10s`   | First retry delay                                         |
| `--retry-max-delay`       | `5m`    | Maximum exponential delay                                 |

Retry delays must be between 1s and 24h, with the maximum at least the initial delay. Flags also accept corresponding `ECHO__` environment variables. Use identical settings on every replica.

## Delivery concurrency and diagnostics

Each dispatcher replica runs its own delivery pool. `--delivery-workers` (`ECHO__DELIVERY_WORKERS`) selects up to 32 concurrent sends, default 4. Each worker claims one notification in a short PostgreSQL transaction, resolves its receiver settings and secrets, commits a 30-second lease, then renders and sends without holding a database connection. The claim has a 20-second send budget; the transport timeout remains 10 seconds. A second short transaction records the outcome only if the lease token still matches and has not expired. Workers are no longer capped by the database pool size, although a small pool can still contend during claims and acknowledgements.

Pending events for each signal/receiver pair are processed in event-ID order. A delayed retry blocks later events for that pair, not other signals using the same receiver. At most one attempt per receiver is in flight across all replicas, leaving workers available for other destinations. Other signals using that receiver can still proceed while a retry is delayed. Manual retries of historical exhausted deliveries are an explicit exception to chronological delivery. Enqueue, removal and retry rescheduling wake the delivery workers; lease expiration is also a persisted wake deadline. Each dispatcher also checks the queue every 30 seconds as a fallback for missed wakeups.

An interrupted attempt leaves its lease until expiration, at which point the next eligible worker may reclaim it using a new token. Only acknowledged attempts consume the retry budget; an interruption may repeat a send with the same delivery ID. Muting, pausing, detaching, moving or deleting a resource can cancel queued work without waiting for network I/O. An already claimed notification may still reach its destination using the settings resolved at claim time. If cancelled, its later acknowledgement cannot restore the queue entry or overwrite the cancellation record.

Workers log operation names, safe database error classifications (SQLSTATE where available), and delivery failure metadata including the stable delivery ID, receiver ID, signal ID and attempt number. Raw provider errors, response bodies and resolved credential values are not logged by queued delivery workers. Delivery is durable and retryable with at-least-once attempt semantics and a bounded budget of acknowledged attempts. Successful delivery is not guaranteed. A receiver must deduplicate using the stable idempotency key if exactly-once effects matter.

## Management listener

See [Monitoring and metrics](monitoring.md#management-listener) for health checks and Prometheus instrumentation. Queue age distinguishes persistent backlog from routine notification traffic. Scheduler lag detects unprocessed monitoring deadlines even during leader outages. Committed delivery outcomes and lease recoveries distinguish application-level retry results from sender calls.

## Access logging

See [Monitoring and metrics](monitoring.md#access-logging).

## Maintenance

See [Maintenance](maintenance.md) for retention, pruning and database optimization.

## Resource tables

See [History and availability](../guides/history.md#resource-tables) for table pagination.

## Operational history

See [History and availability](../guides/history.md) for timeline filters and manual retries.

## Troubleshooting

See [Troubleshooting](troubleshooting.md) for common operational problems.
