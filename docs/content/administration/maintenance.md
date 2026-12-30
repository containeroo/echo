# Maintenance

## Retention and housekeeping

By default, Echo keeps the last 1,000 ordinary successful pings per signal for up to 30 days. Once the ring fills, each new ping replaces the oldest one. Maintenance removes expired timestamps even if a signal stops pinging.

Set `--ping-history-limit` or `ECHO__PING_HISTORY_LIMIT` on the maintenance role. All ingestion replicas use that value. Choose 1 to 1,000,000, or set `0` to keep only the age limit. **Changing the limit rewrites ping history under a write lock.** See [Ping history migration](upgrading.md#ping-history-migration).

### Changing the ping limit

Echo reads flags and environment variables at startup. Increase `--ping-history-revision` (`ECHO__PING_HISTORY_REVISION`) when you change the limit. Restart the maintenance processes, or all replicas in a combined deployment. Keep the revision unchanged for routine restarts.

For example, to lower the default limit from 1,000 to 500 for the first time, set both values in the Deployment.

```yaml
env:
  - name: ECHO__PING_HISTORY_LIMIT
    value: "500"
  - name: ECHO__PING_HISTORY_REVISION
    value: "1"
```

Use the same pair on every maintenance replica. The first replica waits for any running cleanup pass, rebuilds the ring and commits the policy before opening its HTTP listeners. Other replicas with the same settings skip the rebuild. A lower revision or a different limit at the same revision fails startup. Workers running an older revision stop claiming cleanup passes.

**A smaller limit permanently deletes older pings.** To return to 1,000 after this example, use revision `2`. This allows more history to accumulate going forward.

### Rolling restarts

Existing ingestion replicas can still receive requests while PostgreSQL blocks writes to `signal_state` and `signal_pings`. Requests may time out. Schedule large changes during low traffic. Startup logs show the previous limit, new limit, revision and elapsed time.

The Kubernetes examples allow 15 minutes for maintenance startup and 20 minutes for rollout progress. If a resize takes longer, increase the startup probe budget and deployment progress deadline before retrying. A failed transaction leaves the previous ring and policy intact.

### Detailed ping events

Detailed ping events, such as completions with execution summaries, have a separate limit of the same size. A background worker trims them, so their count can temporarily exceed the limit. The ping deletion counter excludes timestamps replaced during ingestion.

### Other history

Echo keeps signal events, completed runs, closed pauses and terminal notifications for 30 days by default. Each category has its own count limit. Echo keeps the newest entries by occurrence, finish or pause end time. Higher IDs break ties. Setting a count limit to `0` leaves age retention in place.

Active runs, open pauses and pending or retrying deliveries stay in the database. Echo also keeps events that notifications still reference. Maintenance removes expired sessions. It leaves expired API tokens and pending identity requests alone.

Migration 010 adds signal IDs to notifications and builds indexes. Allow for write locks and extra disk space. Set retention limits before the first cleanup. Deleting old transitions or pauses can shorten the availability window. Increasing a limit later cannot restore deleted records.

### Request cleanup

Open **Maintenance** to see the latest pass and the next scheduled runs. Select **Request maintenance** to make both enabled schedules due. An idle worker usually picks up the request within five seconds. Repeated requests merge into one. If no maintenance process is running, the request stays pending.

### Cleanup schedule

The maintenance role runs general housekeeping every minute by default. A PostgreSQL advisory lock lets one worker run at a time. The worker alternates between due categories and saves its progress across restarts.

- Each batch commits up to 1,000 primary records, or 4,000 for detailed ping count cleanup. Cascading deletes can remove additional rows.
- Batches pause for 2 ms, or 1 ms while catching up. A pass gives each category a turn before checking its ten-second budget.
- The worker retries unfinished work after one second and failed passes after one minute. It skips locked rows where possible and revisits them later. The connection uses a 100 ms lock timeout and a two-second statement timeout.
- The availability window advances before age cleanup begins. Deletion counters include each committed batch even if a later batch fails.

Under **Last maintenance pass**, expand **Cleanup counts** to see what Echo removed. The ping count is cumulative since the upgrade.

![Maintenance page showing housekeeping schedule and retention settings](/assets/screenshots/maintenance.png)

| Flag                           | Default | Purpose                                                                 |
| ------------------------------ | ------- | ----------------------------------------------------------------------- |
| `--history-retention`          | `720h`  | Signal event, completed execution and closed pause retention (1h–8760h) |
| `--event-history-limit`        | `1000`  | Maximum non-ping events per signal                                      |
| `--run-history-limit`          | `1000`  | Maximum completed executions per signal                                 |
| `--notification-history-limit` | `500`   | Maximum terminal notifications per signal                               |
| `--pause-history-limit`        | `100`   | Maximum closed pauses per signal                                        |
| `--ping-history-limit`         | `1000`  | Ordinary and detailed ping limits per signal, each disabled by `0`      |
| `--ping-history-revision`      | `0`     | Increase when changing the ping limit                                  |
| `--notification-retention`     | `720h`  | Terminal delivery and attempt retention (1h–8760h)                      |
| `--maintenance-interval`       | `1m`    | Normal housekeeping interval (1m–8760h)                                 |

Flags also accept the corresponding `ECHO__` environment variables. Use the same policy on all replicas. Lowering retention can permanently remove data at the next maintenance pass.

See [Operations](operations.md) for worker concurrency and delivery retries. Back up the database and encryption key as described in [Upgrading](upgrading.md).

## Storage dashboard

Open **Maintenance → Storage** to see the size of the entire PostgreSQL database, including unrelated tables. Expand **Storage by history type** to see estimated row counts and table sizes including indexes. PostgreSQL estimates live rows, so recent writes can take time to appear. A ping row holds up to 16 timestamps and their timeline IDs.

Echo records at most one size sample per hour and keeps seven days of samples. The daily growth estimate uses the most recent sample at least 24 hours old. **Scan history** looks for the oldest event across ping chunks and signal events. It stops after two seconds.

PostgreSQL can reuse space after vacuum without shrinking the database files. Check allocated bytes and dead rows alongside the retained ping count.

## Maintenance diagnostics

A `deferred` batch hit a lock, statement timeout or deadlock. A pass can also defer work when it runs out of time. Skipping a locked row does not count as a failed batch. The pending count measures unfinished sweeps.

See [Monitoring and metrics](monitoring.md#maintenance) for the counters and [Retention under sustained ingestion](../reference/development.md#retention-under-sustained-ingestion) for the benchmark.
