# Maintenance

## Retention and housekeeping

Housekeeping also keeps the newest 1,000 ordinary `ping` events per signal by default. Set `--ping-history-limit` (or `ECHO__PING_HISTORY_LIMIT`) to a count from 1 to 1,000,000, or to `0` to disable the count limit. Time-based history retention still applies. This setting applies to existing installations too; older ping events are removed during a later housekeeping run. The limit is not instantaneous, and events needed by delivery processing may be retained longer. Signal transitions and execution records are not subject to this count limit.

A maintenance-role process runs housekeeping every 24 hours by default under a database lock. Signal events and terminal notification deliveries default to 30 days of retention, configured independently. Pending and retrying deliveries are never pruned; events referenced by any retained notification record are also preserved. Expired terminal records are deleted with their attempts, followed by eligible signal events and expired sessions. Completed executions and closed pause intervals follow history retention; active pauses and unfinished executions are retained. Expired API tokens and pending identity requests are not removed by this job.

Pruning uses independently committed batches of up to 1,000 primary records. Availability coverage advances before old history is removed. Pending deliveries, running executions and open pauses remain protected. Deletion counters reflect committed batches even if a run fails; a later run resumes cleanup using the retention policy. Cascaded dependent records (such as delivery attempts) may exceed the primary batch size. Lowering retention is irreversible once a batch commits.

After pruning, Echo runs PostgreSQL `VACUUM (ANALYZE)` on the affected monitoring, delivery and session tables. A failed scheduled run retries after one hour. Open **Maintenance** to inspect the configured intervals, next run, result and deleted record counts, or run housekeeping immediately. Scheduled and manual runs share a PostgreSQL advisory lock across replicas. A manual run keeps the existing schedule.

![Maintenance page showing housekeeping schedule and retention settings](/assets/maintenance.png)

| Flag                       | Default | Purpose                                                                 |
| -------------------------- | ------- | ----------------------------------------------------------------------- |
| `--history-retention`      | `720h`  | Signal event, completed execution and closed pause retention (1h–8760h) |
| `--ping-history-limit`     | `1000`  | Ordinary ping events per signal; `0` disables the count limit           |
| `--notification-retention` | `720h`  | Terminal delivery and attempt retention (1h–8760h)                      |
| `--maintenance-interval`   | `24h`   | Housekeeping interval (1m–8760h)                                        |

Flags also accept the corresponding `ECHO__` environment variables. Use the same policy on all replicas. Lowering retention can permanently remove data at the next maintenance run.

See [Operations](operations.md) for worker concurrency and delivery retries. Back up the database and encryption key as described in [Upgrading](upgrading.md).
