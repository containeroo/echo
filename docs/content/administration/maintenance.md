# Maintenance

## Retention and housekeeping

Echo keeps the newest 2,000 ordinary successful pings per signal. Each new ping replaces the oldest once the ring fills. At one ping per minute this gives roughly 33 hours of detail. A daily signal retains about 5.5 years. Stopping a signal does not expire its history.

Set `--ping-history-limit` or `ECHO__PING_HISTORY_LIMIT` on all replicas. **Changing the limit rewrites ping history under a write lock.** See [Ping history migration](upgrading.md#ping-history-migration).

### Changing the ping limit

New databases start at revision 0. Migration 0020 upgrades a limit of 1,000 at revision 0 to 2,000 at revision 1. Other positive limits keep their stored revision. After the automatic upgrade, use revision 2 for your next change.

Echo reads flags and environment variables at startup. Increase `--ping-history-revision` (`ECHO__PING_HISTORY_REVISION`) when you change the limit. Restart the maintenance processes, or all replicas in a combined deployment. Keep the revision unchanged for routine restarts.

For example, to lower the limit from 2,000 to 500 on a database at revision 0, set both values in the Deployment.

```yaml
env:
  - name: ECHO__PING_HISTORY_LIMIT
    value: "500"
  - name: ECHO__PING_HISTORY_REVISION
    value: "1"
```

Use the same pair on every maintenance replica. The first replica waits for any running cleanup pass, rebuilds the ring and commits the policy before opening its HTTP listeners. Other replicas with the same settings skip the rebuild. A lower revision or a different limit at the same revision fails startup. Workers running an older revision stop claiming cleanup passes.

**A smaller limit permanently deletes older pings.** To return to 2,000 after this example, use revision `2`. This allows more history to accumulate going forward.

### Rolling restarts

Existing ingestion replicas can still receive requests while PostgreSQL blocks writes to `signal_state` and `signal_pings`. Requests may time out. Schedule large changes during low traffic. Startup logs show the previous limit, new limit, revision and elapsed time.

The Kubernetes examples allow 15 minutes for maintenance startup and 20 minutes for rollout progress. If a resize takes longer, increase the startup probe budget and deployment progress deadline before retrying. A failed transaction leaves the previous ring and policy intact.

### Detailed ping events

Detailed ping events, such as completions with execution summaries, have a separate limit of the same size. A background worker trims them, so their count can temporarily exceed the limit. The ping deletion counter excludes timestamps replaced during ingestion.

### Other history

Signal events, completed executions, closed pauses and terminal notifications have independent limits. Echo keeps open pauses, active runs, pending deliveries and events that deliveries still reference. Removing a terminal notification also removes its attempts.

### Availability

The chart covers 30 days by default. Echo keeps the timestamps of missing transitions, outages and pauses within the reporting window even when cleanup removes the detailed records. Activity can therefore show fewer entries than the chart. Increasing the window cannot recover missing history.

### Request cleanup

Select **Request maintenance** to schedule a full reconciliation, session cleanup, storage sampling and history pruning. The request returns before the worker finishes. Expand **Cleanup counts** to inspect the last pass. The detailed ping counter is cumulative since the upgrade.

### Cleanup schedule

The maintenance worker checks for queued signals every five seconds when idle. PostgreSQL records one request per signal and category in the same transaction as the history change. A database lock admits one worker at a time. The worker checks expired sessions every 15 minutes, samples storage hourly and reconciles history limits and cleans up availability daily. A change to the configured count limits also schedules reconciliation.

- Each batch handles up to 100 signals and removes up to 1,000 primary records or 4,000 detailed ping events.
- A pass gives each category a turn before checking its ten-second budget. The worker retries unfinished work after one second and failed passes after one minute.
- Expired sessions are removed independently of signal history. PostgreSQL handles vacuuming.

![Maintenance page showing cleanup, storage and history limits](/assets/screenshots/maintenance.png)

| Flag                           | Default | Scope                                                   |
| ------------------------------ | ------: | ------------------------------------------------------- |
| `--ping-history-limit`         |    2000 | Ordinary pings and detailed pings, separately           |
| `--ping-history-revision`      |       0 | Increase when resizing the ping ring                    |
| `--metric-history-limit`       |    2000 | Samples per metric                                      |
| `--event-history-limit`        |    1000 | Other events per signal                                 |
| `--run-history-limit`          |    1000 | Completed executions per signal                         |
| `--notification-history-limit` |     500 | Terminal notifications per signal                       |
| `--pause-history-limit`        |     100 | Closed pauses per signal                                |
| `--availability-retention`     |    720h | Reporting window from 1h to 8760h                       |
| `--allow-unlimited-history`    |   false | Permit zero limits for unlimited history except metrics |

Count limits accept 1 through 1,000,000. With unlimited history enabled, setting an eligible count limit to zero allows indefinite growth. Use identical settings on all replicas.

## Storage dashboard

Open **Maintenance → Storage** to see the size of the entire PostgreSQL database, including unrelated tables. Expand **Storage by history type** to see estimated row counts and table sizes including indexes. PostgreSQL estimates live rows, so recent writes can take time to appear. A ping row holds up to 16 timestamps and their timeline IDs.

Echo records at most one size sample per hour and keeps seven days of samples. The daily growth estimate uses the most recent sample at least 24 hours old. **Scan history** looks for the oldest event across ping chunks and signal events. It stops after two seconds.

PostgreSQL can reuse space after vacuum without shrinking the database files. Check allocated bytes and dead rows alongside the retained ping count.

## Maintenance diagnostics

A `deferred` batch hit a lock, statement timeout or deadlock. A pass can also defer work when it runs out of time. Skipping a locked row does not count as a failed batch. The pending count on the Maintenance page measures distinct queued signals. The metrics report unfinished sweeps.

See [Monitoring and metrics](monitoring.md#maintenance) for the counters and [Retention under sustained ingestion](../reference/development.md#retention-under-sustained-ingestion) for the benchmark.
