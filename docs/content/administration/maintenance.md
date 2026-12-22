# Maintenance

## Retention and housekeeping

A maintenance-role process initializes the shared maintenance schedule and runs general housekeeping every minute by default under a PostgreSQL advisory lock. Other roles and development seed commands do not reconfigure the persisted schedule. Ping count retention uses a separate adaptive schedule under the same lock. Signal events, completed executions and closed pause intervals default to 30 days of history retention; terminal notification deliveries have an independent 30-day retention. Pending and retrying deliveries, active runs and open pauses are never pruned. Events referenced by retained notification records are preserved. Expired sessions are removed by maintenance, not by login or ingestion handlers. Expired API tokens and pending identity requests are not removed by this job.

Housekeeping also keeps the newest 1,000 `ping` events per signal by default. Set `--ping-history-limit` (or `ECHO__PING_HISTORY_LIMIT`) to a count from 1 to 1,000,000, or to `0` to disable the count limit. Time-based history retention still applies. The count limit does not remove failures, recovery events or other transitions, and actual execution records are retained independently. Events needed by delivery processing may remain longer. This is an eventual limit, not a per-request storage quota. Count retention retries one second after productive or unfinished passes, doubles its delay after empty passes up to one minute, and persists both its deadline and backoff across restarts. General housekeeping keeps its own configured interval; disabling ping count retention skips only its own schedule. An idle installation may still accumulate up to a minute of new history before the first cleanup.

General housekeeping applies four additional per-signal count limits independently of the ping schedule. It orders non-ping events by occurrence time, completed runs and terminal notifications by finish time, and closed pauses by end time. Higher IDs win timestamp ties. Set any limit to `0` to disable that count limit while keeping age retention. Each category saves its own signal cursor across restarts. Pending work, open pauses and active runs do not consume the completed-history quotas. Older events required by notifications can remain above the event limit.

**Upgrade impact.** Migration 010 backfills signal IDs on notification records and builds indexes. Plan for write locks and additional storage during the upgrade. The first maintenance pass can permanently remove recent history above the new limits. Set the limits before starting maintenance if you need to preserve existing records. Removing older transitions or pauses can shorten the availability reporting window for that signal. These asynchronous limits do not guarantee a maximum database size.

Cleanup rotates between categories using independently committed batches of at most 1,000 primary records (4,000 for ordinary ping count retention). Batches normally yield for 2 ms. When a due schedule has unfinished sweeps from its previous pass, batches yield for 1 ms until that pass ends. The pending sweep count measures unfinished work, including contention, without counting every expired row. The worker attempts every category and then stops after a roughly ten-second work budget. A pass can overrun that budget while finishing an operation or the first round. Remaining work resumes after a short delay. Both schedules share the same worker, connection and cooperative budget; when both are due, categories rotate together. The ping-history scan cursor is persisted so large installations continue from the previous page across passes and restarts. Locked rows are skipped where possible and revisited later; the dedicated connection has a 100 ms lock timeout and a two-second statement timeout. Cascaded dependent records may exceed the primary batch size. Maintenance shares PostgreSQL CPU, storage and locks with foreground traffic, so the bounds reduce interference but do not guarantee zero latency impact. If deletion throughput is lower than ingestion, retained history can exceed the target.

Availability coverage advances using a persisted monotonic retention boundary before age-based deletion. Earlier per-signal boundaries remain valid. Deletion counters reflect committed work even if a later batch fails. Lowering retention is irreversible once records are deleted.

Open **Maintenance** to inspect the schedule and latest pass, or select **Request maintenance** to persist a background request. A maintenance-role worker observes the request on its next check (normally within five seconds when idle); repeated requests coalesce. The browser never runs the cleanup itself. If no maintenance-role process is running, the request remains pending. Pending work is rescheduled after one second; failed passes retry after one minute. A manual request makes both enabled schedules due. The maintenance page shows both deadlines and the most recent pass, which may have processed count retention alone. PostgreSQL autovacuum and autoanalyze manage reusable space and planner statistics; Echo no longer issues routine `VACUUM (ANALYZE)`. Deletion does not guarantee that physical database files shrink. Monitor dead tuples, autovacuum, disk growth and cleanup throughput on busy installations.

![Maintenance page showing housekeeping schedule and retention settings](/assets/maintenance.png)

| Flag                           | Default | Purpose                                                                 |
| ------------------------------ | ------- | ----------------------------------------------------------------------- |
| `--history-retention`          | `720h`  | Signal event, completed execution and closed pause retention (1h–8760h) |
| `--event-history-limit`        | `1000`  | Maximum non-ping events per signal                                      |
| `--run-history-limit`          | `1000`  | Maximum completed executions per signal                                 |
| `--notification-history-limit` | `500`   | Maximum terminal notifications per signal                               |
| `--pause-history-limit`        | `100`   | Maximum closed pauses per signal                                        |
| `--ping-history-limit`         | `1000`  | Ping events per signal; `0` disables the count limit                    |
| `--notification-retention`     | `720h`  | Terminal delivery and attempt retention (1h–8760h)                      |
| `--maintenance-interval`       | `1m`    | Normal housekeeping interval (1m–8760h)                                 |

Flags also accept the corresponding `ECHO__` environment variables. Use the same policy on all replicas. Lowering retention can permanently remove data at the next maintenance pass.

See [Operations](operations.md) for worker concurrency and delivery retries. Back up the database and encryption key as described in [Upgrading](upgrading.md).

## Storage dashboard

Administrators can open **Maintenance → Storage** to see the size of the entire PostgreSQL database, including any unrelated tables in the same database. The history table shows allocated space including indexes and PostgreSQL live row estimates, which can lag recent writes. Deleting rows makes space available for reuse and may leave allocated size unchanged.

General housekeeping samples size at most hourly and discards samples older than seven days. Estimated daily change uses the newest sample at least 24 hours old and normalizes the difference to one day. **Scan history** requests the exact oldest event timestamp with a two-second timeout. It may scan the entire event table. Unfinished sweeps on the page show the last recorded progress of each schedule and include skipped work due to contention.

## Maintenance diagnostics

Maintenance-role processes expose optional process-local Prometheus counters and histograms for completed passes, batch attempts and committed primary record deletions. A `deferred` batch encountered a lock, statement deadline or deadlock; a deferred pass can also simply mean its work budget expired with more work remaining. Counts exclude rolled-back deletions. Skipped locked rows do not appear as failed batches. Compare the rate of ping history pruning with the committed ping rate while a backlog exists, and monitor event table allocation and ingestion latency. Cleanup can exceed the eventual count target while under sustained overload.

See [Monitoring and metrics](monitoring.md#maintenance) for the metric names and [Development](../reference/development.md) for the retention benchmark.
