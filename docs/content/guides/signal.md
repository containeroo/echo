# Signals

A signal belongs to one group and monitors a periodic activity. Its generated UUID is permanent.

To show signal health outside Echo, see [Sharing and public status pages](sharing.md).

## Schedules

The signal editor estimates ping history from the interval or the average gap between upcoming cron runs. Irregular schedules, missed pings and extra reports can change actual coverage. Availability uses its own reporting window.

Interval schedules measure time from the latest ping (or start when tracking executions), or from arming until the first report. Cron schedules follow five-field expressions in the selected timezone. The grace period begins at the scheduled time. Use Go durations such as `15m`, `24h` or `168h`.

| Cron           | Meaning            |
| -------------- | ------------------ |
| `*/15 * * * *` | Every quarter hour |
| `0 8 * * 1`    | Monday at 08:00    |
| `0 2 * * *`    | Daily at 02:00     |

The cron editor automatically previews the next five scheduled pings and their deadlines, including the configured grace period. The preview uses the same timezone and cron parser as the scheduler, including daylight-saving transitions. It describes common cron patterns in plain language and shows the exact expression for more complex schedules. Refresh manually using the icon in the preview header. These are hypothetical future occurrences, not a change to the saved signal or its current deadline.

New signals remain Waiting until the first ping unless **Save and start now** is selected. The browser editor shows `1m0s` as an example placeholder for new interval and cron signals. Leaving the field empty means no grace period, equivalent to `0s`; existing configured values are preserved. The REST API retains its existing defaults. Cron schedules show the configured timezone beside the expression and a plain-language description for common patterns.

Editing a signal without changing its schedule preserves the stored cron deadline. Changing the schedule recalculates it from the existing scheduling baseline; explicitly arming a waiting signal initializes its deadline. Declarative updates and adoption do not arm existing signals.

### Interval schedules

An interval is relative to the last accepted schedule check-in. For a success-only job, that is the successful ping. For an execution with a start report, it is the start. An armed signal without a report uses its arming time.

For example, with an interval of `1h` and grace of `5m`:

```mermaid
flowchart TB
    A["10:00 - First check-in or arm signal"] --> B["11:00 - Next expected check-in"]
    B --> C{"Report received before 11:05?"}
    C -->|Yes| D["Advance interval from report time"]
    C -->|No| E["11:05 - Missing"]
    D --> F["Next deadline = check-in + 1h + 5m"]
    E --> G["Record Missing and notify eligible receivers"]
```

A successful standalone ping at 10:58 would move the next expected ping to 11:58, with a deadline of 12:03. The diagram shows the deadline path when no earlier report has already advanced the schedule. An explicit failure or execution timeout can mark the signal Missing before grace expires.

### Cron schedules

Cron uses calendar occurrences rather than a rolling interval. With `0 2 * * *`, timezone `UTC` and grace of `15m`, the daily scheduled check-in is at 02:00 UTC.

```mermaid
flowchart TB
    A["02:00 UTC - Scheduled occurrence"] --> B["Grace window until 02:15"]
    B --> C{"Check-in before 02:15?"}
    C -->|"Yes, e.g. 02:07"| D["Next cron occurrence: tomorrow 02:00"]
    C -->|No| E["02:15 - Missing"]
    E --> F["Record Missing and notify eligible receivers"]
    D --> G["Next deadline: tomorrow 02:15"]
```

A check-in at 02:07 does not move tomorrow's occurrence to 02:07. Echo calculates the next matching cron occurrence after the accepted report or arming time. The configured timezone determines calendar occurrences, including daylight-saving transitions. The grace period is added to each occurrence.

## Signal states

| State   | Meaning                                                                                                                               |
| ------- | ------------------------------------------------------------------------------------------------------------------------------------- |
| Waiting | The signal is not armed and has not received its first ping.                                                                          |
| Active  | The signal is armed and the expected deadline plus grace period has not expired.                                                      |
| Missing | A failure was reported explicitly, a runtime limit was exceeded, or the expected deadline plus grace period expired without a report. |
| Paused  | Schedule and runtime monitoring are suspended until resumption.                                                                       |

### Health transitions

```mermaid
flowchart TB
    W[Waiting] -->|"Arm, start or success"| A[Active]
    W -->|"Explicit failure"| M[Missing]
    A -->|"Expected check-in plus grace expires"| M
    A -->|"Failure or runtime timeout"| M
    A -->|"Accepted start or success"| A
    M -->|"Successful standalone ping or eligible run recovery"| A
    M -->|"Start or repeated failure"| M
```

This describes health transitions, not the execution outcome. A start alone does not restore an outage. A late standalone success can record a Missing event and a restoration in the same transaction if the scheduler has not recorded the missed deadline yet. See [Maximum runtime and scheduling](#maximum-runtime-and-scheduling) for correlated recovery.

Both `GET /ping/{id}` (plain curl) and `POST /ping/{id}` return `200 OK` with the plain-text body `OK` on success. Unknown slugs return `404 Not found`, invalid credentials return `401 Unauthorized`, and unsupported methods (including HEAD) return `405 Method not allowed`, all as plain text. POST is recommended for scheduled jobs because GET can be triggered by link scanners or prefetchers; enable bearer authentication for sensitive signals. A successful uncorrelated ping received after a signal was missing records a **Signal restored** event and queues a notification. Correlated execution recovery follows the rules below. Signal restored is an event, not a fourth state.

## Report an explicit failure

Append `/fail` to either the permanent UUID or the custom ping URL to report a failed job immediately, without waiting for the interval or grace period:

```sh
curl --fail -X POST https://echo.example.com/ping/nightly-backup/fail
```

For a secured signal, supply the same signal bearer token as for a successful ping:

```sh
curl --fail -X POST https://echo.example.com/ping/nightly-backup/fail \
  -H "Authorization: Bearer ${ECHO_PING_TOKEN}"
```

Both GET and POST are accepted and return the same plain-text status codes as regular pings. POST is recommended. A failure transitions even a waiting signal to Missing, records a Missing event and queues notifications for receivers configured to notify on Missing. Repeated failure reports while Missing record failure activity without duplicate Missing transitions or deliveries. The last successful ping is preserved. A subsequent successful uncorrelated ping restores the signal and queues restoration notifications according to receiver preferences. A correlated completion must satisfy the execution recovery rules below. Failure reports do not require an API token or browser session; secured signals require their own ping token.

### Optional failure messages

Enable **Store failure messages** in the signal editor's Ping endpoint section (disabled by default). Send a short diagnostic as the raw UTF-8 POST body to `/fail` or a nonzero numeric exit-code endpoint. The message does not determine whether a report succeeds or fails.

```sh
curl -fsS -X POST --data-binary 'Destination filesystem is full' "$PING_URL/fail"

# With a correlated execution and a numeric exit code:
curl -fsS -X POST --data-binary 'Destination filesystem is full' "$PING_URL/7?rid=$RID"
```

Include the signal bearer credential when required. Keep messages short (at most 2048 bytes, not characters). Ordinary text whitespace is accepted; malformed UTF-8 and other control characters are rejected. An oversized failure body returns 413; an invalid body returns 400. Neither rejection records the report, so retry with a valid diagnostic or an empty body. GET and successful/start reports ignore failure bodies. Progress POST reports have their own optional text body. Empty failure reports are valid.

```mermaid
flowchart TB
    A[Failed POST report] --> B{Valid bounded text?}
    B -->|No| C[Reject report]
    B -->|Yes| D{Signal credential valid?}
    D -->|No| E[Reject report]
    D -->|Yes| F{Store failure messages enabled?}
    F -->|No| G[Record failure without message]
    F -->|Yes| H[Record failure and diagnostic]
    G --> I[Apply existing health rules]
    H --> I
```

Valid diagnostic bodies are discarded when storage is disabled. Retained diagnostics open in a **Failure message** dialog in Executions, with the completion time, exit code (when recorded) and a copy action. In Activity they remain expandable and searchable. They follow existing execution and event retention, including event retention for pending deliveries. Turning the setting off does not erase earlier diagnostics. Duplicate correlated reports never replace retained messages. While manually or temporarily paused, failure diagnostics are retained if enabled but health alerts are suppressed. The original missing event snapshots its own diagnostic for delivery and retries; a later failure does not rewrite or resend the first notification. A missing event caused only by a schedule or runtime deadline has no script-supplied message.

![Signal activity with an expanded failure diagnostic](/assets/screenshots/signal-activity.png)

The optional notification-template variable `.FailureMessage` is separate from `.Reason`. Existing receiver templates are unchanged. Include it explicitly where appropriate, and use `json` when constructing JSON payloads. See [Notification templates](notification-templates.md). Never submit credentials, personally sensitive data or full process logs. Messages are escaped in the browser, but may be forwarded to receivers if their templates include the field. Use secured signals for untrusted networks. The REST setting is `failure_messages` (boolean, default false); full replacement requests must include it to keep it enabled.

## Custom metrics

Open **Edit signal → Metrics** and add a metric such as `files_failed`. For a chart without alerts, leave the conditions empty. To allow one bad result, set **Healthy when** to **Equal to**, **Value** to **0** and **Alert after** to **2**.

Send a JSON POST to the ping URL with `/report` appended. Add the usual bearer token for a secured signal.

```sh
curl -fsS -H 'Content-Type: application/json' \
  --data '{"metrics":{"files_failed":3}}' "$PING_URL/report"
```

The **Metrics** tab shows the latest value, chart, thresholds and consecutive violations. With the settings above, the second consecutive nonzero report triggers `metric_failed`. Further violations stay silent. The next zero triggers `metric_recovered`. Missing keys leave their streaks unchanged. A ping without metrics still updates the schedule.

A condition describes a passing value. Choose greater than (`gt`), at least (`gte`), less than (`lt`), at most (`lte`), equal (`eq`) or different (`ne`). Each condition has an independent streak. The default is one violation and the maximum is 1,000. While a signal remains paused, Echo stores samples without advancing streaks. Editing a metric's conditions clears its streaks.

Echo evaluates each sample in the transaction that records the report. A condition failure still returns HTTP 200 and leaves the job outcome unchanged. A failed job can report measurements too. Use `/report` for success, `/report/fail` for explicit failure or `/report/7` (for example) for a numeric exit code. Include `?rid=...` for correlated completions. Replaying a retained completion ID does not add samples. An optional `message` field follows the existing success summary or failure message setting.

A POST to `/report` or `/report/{action}` must contain a JSON body with a nonempty `metrics` object. Ordinary pings ignore their body, including arbitrary webhook JSON. Use plain text for existing diagnostics. Start, heartbeat and progress reports do not accept metrics. Unknown names, nulls, nonnumeric values and invalid JSON reject the whole report with HTTP 400. JSON bodies over 16 KiB return HTTP 413.

Configure up to 10 metrics per signal and five conditions per metric. Names and optional unit labels use up to 64 ASCII letters, digits and underscores and cannot start with a digit. Names are case-sensitive. Echo stores double-precision values as reported. Units are labels only.

Each metric retains its newest 2,000 observations by default. Removing or renaming a metric deletes its history. Signal ping retention and metric retention have independent count limits.

## Execution monitoring

Use [echoctl](../echoctl/reporting.md) to wrap a command and report its execution lifecycle automatically, or send the following reports directly.

### Execution summaries

Enable **Store execution summaries** in the Execution monitoring section to retain an optional short success summary (disabled by default). Failure diagnostics continue to use the independent **Store failure messages** setting. Submit raw UTF-8 text with an explicit `/0` POST completion, for example:

```sh
curl -fsS -X POST --data-binary "Backed up 428 files; checksums verified" "$PING_URL/0?rid=$RID"
```

The same 2048-byte limit, text validation and bearer authentication as for failure reports apply. Valid text is discarded if storage is disabled; Echo ignores ordinary plain-text ping bodies and GET bodies. The summary does not affect execution health. Duplicate correlated reports cannot overwrite the first completion. Summaries appear in Executions and in Activity under the All or Ping filters, or with the restored event if the completion restores the signal. They are searchable, follow existing history retention, and are available as `.ExecutionSummary` in restored-notification templates. No additional notification is emitted for routine successes. Avoid sending credentials or sensitive logs. The REST setting is `success_summaries`; include it in full replacement requests to keep it enabled.

Start pings are optional. Existing success-only jobs do not need to change. Each start opens an execution and each completion closes it. Runtime is measured on the server, between receipt of the start and receipt of the completion.

| Path                                    | Meaning                                           |
| --------------------------------------- | ------------------------------------------------- |
| `/ping/{id}/start`                      | Start a run                                       |
| `/ping/{id}/heartbeat?rid=<uuid>`       | Refresh an active run’s liveness deadline         |
| `/ping/{id}/progress?rid=<uuid>`        | Refresh progress and liveness deadlines           |
| `/ping/{id}`                            | Successful completion without a numeric exit code |
| `/ping/{id}/fail`                       | Failed completion without a numeric exit code     |
| `/ping/{id}/0`                          | Successful completion with exit code 0            |
| `/ping/{id}/1` through `/ping/{id}/255` | Failed completion with the supplied exit code     |

Both permanent IDs and ping aliases work. All paths accept GET and POST, use the same signal bearer credential, and return the existing plain-text responses. Invalid action paths, malformed UUIDs and repeated `rid` parameters return 400. Run IDs are not credentials.

### Correlate concurrent executions

Pass `?rid=<uuid>` with the same UUID on start and completion. Generate a fresh UUID for every invocation, not for every request or retry. Explicit IDs are scoped to one signal. Repeating a start or reporting a completion for an already terminal ID does not reopen the execution or duplicate its outcome while that row is retained. A completion arriving before its start is recorded without runtime; subsequent reports for that ID do not rewrite history.

```sh
#!/bin/sh
set -u
RID=$(uuidgen)
curl -fsS -X POST "$PING_URL/start?rid=$RID" || exit 1
if /usr/local/bin/backup; then
    status=0
else
    status=$?
fi
curl -fsS -X POST "$PING_URL/$status?rid=$RID" || true
exit "$status"
```

For a secured signal, include `-H "Authorization: Bearer ${ECHO_PING_TOKEN}"` in both requests. With no run ID, only one implicit execution can be open at a time. Duplicate unkeyed starts while it is open are ignored; a completion closes that execution. Repeated standalone pings cannot be deduplicated without an ID. After an implicit timeout, unkeyed completions are ignored until a new implicit start (or until the terminal row is pruned). Use explicit IDs whenever runs may overlap or delayed completion reports are possible.

### Execution lifecycle

Each explicit run ID identifies one execution within a signal. Use distinct IDs for overlapping jobs. The diagram assumes valid, authorized reports and a previously unused run ID.

```mermaid
flowchart TB
    A["Receive /start with run ID"] --> B["Open running execution and advance schedule"]
    B --> C["Capture maximum runtime deadline if enabled"]
    C --> D{"First terminal event"}
    D -->|"Success or exit code 0"| S["Succeeded"]
    D -->|"Failure or nonzero exit code"| F["Failed"]
    D -->|"Runtime deadline reached"| T["Timed out"]
    S --> E["Record completion and measured runtime"]
    F --> E
    T --> H["Record timeout and failure reason"]
    E --> I["Update signal health"]
    H --> I
```

A duplicate start leaves an open execution unchanged. A retained explicit run ID that is already terminal is not reopened by another start or completion. A completion without a start creates a terminal execution without a measured runtime if it carries an explicit run ID or numeric exit code. An ordinary unkeyed ping or failure without a matching start records activity only. If no maximum runtime is configured, an unfinished run has no runtime deadline.

### Runtime warnings and stalled executions

Configure these optional durations independently in the signal editor or REST API. Empty values and `0s` disable the corresponding limit. Limits are snapshotted on start; configuration changes apply to new runs, not currently running executions.

| Setting           | REST field          | Effect                                                                                                                                               |
| ----------------- | ------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| Runtime warning   | `runtime_warning`   | Once per running execution, record a warning and notify enabled assigned receivers that accept Missing notifications. Signal health does not change. |
| Maximum runtime   | `max_runtime`       | Mark the run Timed out and the signal Missing at its hard deadline.                                                                                  |
| Heartbeat timeout | `heartbeat_timeout` | Mark the run Stalled and signal Missing if no liveness or progress report arrives in time.                                                           |
| Progress timeout  | `progress_timeout`  | Mark the run Stalled and signal Missing if no explicit progress report arrives in time. Automatic heartbeats cannot renew this deadline.             |

Runtime warning must be below maximum runtime when both are enabled. Warnings are distinct `runtime_warning` events in Activity and are visible in Executions; they never count as downtime. A hard deadline already exceeded suppresses a stale warning. Missing and Restored notifications continue to use the normal lifecycle. Review custom receiver templates using the Slow execution preview before enabling warnings. Existing templates are not rewritten. No separate warning receiver selector is introduced.

Liveness and progress deadlines begin at the start report. Configure a timeout longer than the expected interval between the corresponding reports. Progress proves liveness too, but neither heartbeat nor progress advances the signal schedule or marks a run successful. Use a fresh explicit UUID when starting an execution with either timeout enabled. Unkeyed starts are rejected for those signals; ordinary success-only pings remain supported and do not create monitored running executions.

```sh
RID=$(uuidgen)
curl -fsS -X POST "$PING_URL/start?rid=$RID"
curl -fsS -X POST "$PING_URL/heartbeat?rid=$RID"
curl -fsS -X POST --data-binary 'Archive uploaded' "$PING_URL/progress?rid=$RID"
curl -fsS -X POST "$PING_URL/0?rid=$RID"
```

Send the existing bearer token with every report for secured signals. Both update endpoints require an explicit run ID and an existing run. Unknown IDs return 404. Reports for retained terminal runs are harmless no-ops. At the exact deadline, expiry wins; a late heartbeat, progress report or completion cannot reopen the expired run. A fresh successful execution can restore the signal under the existing recovery rules.

Progress POST bodies optionally contain bounded plain text (at most 2048 UTF-8 bytes, using the same validation as failure bodies). Only the latest nonempty progress message is retained on that run, visible to authorized group viewers in Executions. Sending text explicitly opts into retaining it; no stdout or stderr is captured by Echo. Never send credentials or sensitive logs. GET reports update timestamps only. Progress messages are not included in notification payloads or REST events. Retention follows execution history retention. Pausing suspends all execution deadlines, and resumption excludes the suspended interval; progress and heartbeat reports during a pause update their respective timestamps without resuming monitoring. The earliest hard deadline determines expiry, with runtime, heartbeat and progress precedence for exact ties.

### Automatic runtime degradation detection

Open **Runtime degradation** in the signal editor and set **Runtime increase (%)** (or set `degradation_percent` in a full REST signal replacement). This is independent of the running-execution warning and maximum runtime settings. A slow successful execution stays successful and does not change signal health or availability.

| Setting                      | REST field                | Example                                             |
| ---------------------------- | ------------------------- | --------------------------------------------------- |
| Required percentage increase | `degradation_percent`     | `50` (zero or omitted disables detection)           |
| Minimum absolute increase    | `degradation_minimum`     | `10s` (zero or omitted disables the absolute floor) |
| Consecutive anomalies        | `degradation_consecutive` | `3` (zero or omitted uses 3)                        |

During normal operation the detector compares each measured successful completion with the rolling median of up to 30 preceding retained measured successful completions, excluding the new run. At least 10 previous samples are required to establish a baseline. The first anomaly holds that comparison median until a normal measured success resets the streak. Holding the reference prevents a sustained slowdown from teaching the detector that the degraded runtime is normal. Both thresholds must be met: with a 30s median, 50% and 10s require at least 45s. Failed, expired, incomplete and success-only reports without a measured start do not advance or reset the streak. Repeated correlated reports do not count again while their execution rows are retained. Completions during a pause do not evaluate the detector, but retained measured successes can contribute to later baselines. The current policy applies at completion, not start.

Each anomalous run is marked in Executions. After the configured streak, Echo records one `runtime_degraded` event and sends a notification through enabled assigned receivers that accept Missing notifications. The first subsequent measured success within the configured thresholds of the held baseline records `runtime_recovered` and notifies receivers that accept Restored notifications. These events have no outage duration. The dashboard and signal detail show a separate degradation warning, never a new health state.

The Executions duration chart overlays the actual comparison baseline recorded for each evaluated run, independent of the selected statistics window. Earlier runs without recorded baselines remain visible without fabricated comparison points. The baseline rolls again after recovery. This detector identifies changes relative to recent behavior, not a permanent service-level objective; gradual drift below both thresholds can still escape detection. Use a fixed runtime warning or maximum runtime as well if a fixed limit matters. History retention must preserve at least 10 measured successes to establish a new baseline; a held reference survives pruning and restarts. Changing or disabling the policy resets the current streak and warning without sending a recovery event; historical comparisons and previously queued notifications remain unchanged. Include the degradation settings in full REST replacements to retain them. Versions of echoctl whose declarative manifest support predates these fields cannot preserve them in a full apply; use the browser, REST API or deployment-managed YAML for those signals.

To accept a legitimate permanent increase, open **Executions** and select **Reset baseline** beside the duration chart. Confirm the action to clear the degradation warning and start learning again. Only executions started after the reset qualify for the new baseline; ten new measured successes are required before the next comparison. Existing execution outcomes, chart comparisons, health and notification history remain unchanged. Resetting records a `runtime_baseline_reset` activity event, not a recovery notification. Previously queued notifications are not cancelled. Group members and managers can reset the baseline, including for configuration-managed signals; viewers cannot. The cutoff survives restart, pruning and configuration changes. There is no automatic adaptation.

### Maximum runtime and scheduling

Set **Maximum runtime** independently of grace, e.g. `2h`. Empty or `0s` disables runtime deadlines. The limit is captured when each run starts, so editing it affects future runs, not already-running executions. With runtime monitoring enabled, every unfinished execution has its own deadline, including when the signal is already Missing. A completion after timeout does not replace the recorded timeout. The scheduler wakes when the next schedule or run deadline changes; it does not poll.

For start-based monitoring, a start satisfies the scheduled check-in and advances the next expected start. A matching completion updates the last successful ping but does not advance that start-based schedule. The next expected start is still monitored while earlier executions run, allowing overlapping jobs. Without a start, successful completion retains the original success-only scheduling behavior.

Running and Late (within grace) are activity indicators, independent of the Waiting, Active and Missing health states. A start never restores an outage. A successful correlated run restores a Missing signal only if it started after the latest failure and the next expected check-in has not already expired. An older concurrent success cannot conceal a newer failure. An uncorrelated success-only report retains its existing recovery semantics.

![Signal editor with maximum runtime and failure-message storage enabled](/assets/screenshots/signal-configuration.png)

### Schedule deadlines and runtime deadlines

For an interval of `1h`, grace of `5m` and maximum runtime of `20m`, a start at 10:00 creates two independent obligations:

```mermaid
flowchart TB
    Start["10:00 - Start accepted"] --> Schedule["Schedule: next start expected at 11:00"]
    Start --> Runtime["Run: finish before 10:20"]
    Schedule --> Grace["Grace until 11:05"]
    Grace --> Miss["No next start: Missing at 11:05"]
    Runtime --> Completion{"Completion before 10:20?"}
    Completion -->|Yes| Finish["Record success or failure and runtime"]
    Completion -->|No| Timeout["Timed out: Missing at 10:20"]
```

A successful completion at 10:12 records a 12-minute runtime but does not shift the next expected start to 11:12. If the next start arrives while an earlier execution is still running, its own runtime deadline is independent. The earliest pending deadline wakes the scheduler; already alerting signals still have their outstanding runtime deadlines monitored.

### Recovery after a failed execution

A successful execution with a matching start updates the last successful ping, but restores Missing health only when both recovery conditions are satisfied.

```mermaid
flowchart TB
    A["Successful completion of a started run"] --> B{"Signal Missing after checking schedule?"}
    B -->|No| C["Record successful execution"]
    B -->|Yes| D{"Run started after outage start and latest failure?"}
    D -->|No| E["Keep Missing; record successful execution"]
    D -->|Yes| F{"Next expected check-in still within deadline?"}
    F -->|No| E
    F -->|Yes| G["Restore Active and notify eligible receivers"]
```

This prevents an older concurrent run from hiding a newer failure. An uncorrelated success-only ping instead follows the original recovery rules. A terminal run ID cannot be used to undo its timeout.

### Execution history and statistics

Open the signal details and select **Executions** to see running executions, completion times, runtime, numeric exit codes, outcomes and run IDs. Overview shows health, ping URLs and availability, with a read-only **View configuration** dialog; Activity contains the filterable operational timeline. Each tab has a bookmarkable URL. **New signal** and **Edit signal** open the same configuration dialog over the originating signal list or current monitoring tab. Closing or saving returns to that page, including the selected execution window or activity filters. Click outside, press Escape or use Cancel to close; modified forms ask whether to keep editing, discard or save. Live background refresh is suspended while editing. The signal header and execution results refresh every 10 seconds while the page is visible, with elapsed counters updating locally every second. Activity filtering and pagination remain independent. Select 24h, 7d or 30d for the execution history and aggregate statistics. Expand **Detailed statistics** to see the median, 95th percentile, minimum and maximum when measured runs exist. The table shows up to 100 rows with running executions first; the chart shows the latest 60 measured completions. Green circles indicate successful runs, red crosses indicate failed runs, and orange triangles indicate successful runs classified as runtime anomalies. Statistics cover every retained terminal execution in the selected window, not only displayed rows. The success rate includes failed and timed-out runs; average, median, p95, minimum and maximum runtime exclude timeouts and reports without starts. Ordinary pings and unkeyed failures without execution context appear in Activity rather than Executions. Execution statistics are not general ping success rates.

Open **Failure message**, **Execution summary** or **Latest progress** in the execution table to inspect and copy the recorded text without changing the table layout. Live refresh is suspended while the message dialog is open. Close it to return to the same row.

The **Execution duration** chart spaces completions evenly **By run**. Switch to **By time** to see gaps between jobs. The dashed period median and dotted P95 lines cover all measured completions in the selected window. The thicker solid runtime baseline shows the historical comparison used for degradation detection where available. A compact legend below the chart explains the line styles and marker shapes. Hover or tap a point to inspect its completion time, duration and result. With the chart focused, use the arrow keys to step between runs, Home for the oldest shown or End for the latest.

![Execution statistics, runtime chart and execution history for a database backup](/assets/screenshots/signal-executions.png)

Completed executions follow the existing history retention policy. Active executions are never deleted by retention; set a maximum runtime to avoid indefinitely open runs. Only opt-in failure diagnostics are retained from request bodies, as described above; process output is not collected automatically.

## Custom ping URLs

The permanent generated UUID URL always works. New signals created in the browser enable **Use ping alias** by default and suggest a **Ping alias** based on the name. Automatically generated aliases receive numeric suffixes when necessary; an explicitly entered duplicate is rejected. Disable the switch to use only the UUID. Existing signals keep their saved alias settings. Enabling an alias on a signal without one suggests its name; saving an existing signal requires an available alias. REST API alias semantics remain unchanged. The custom alias provides a globally unique readable URL, such as `/ping/nightly-backup`. Names accept 1–32 lowercase ASCII letters, digits and hyphens, starting and ending with a letter or digit. Both addresses share the same bearer-token requirement, schedule and history and are preserved when moving a signal to another group. The dashboard copies the custom URL when enabled. Changing or removing an alias stops accepting its previous URL; released names can be used by other signals, so update old ping clients before releasing a name. Use the permanent UUID for integrations that must never change. Enable bearer authentication for predictable custom names.

## Ping authentication

Enable **Require authentication** when creating or editing a signal. Echo generates a random 256-bit token by default (43 unpadded Base64url characters); a custom high-entropy URL-safe token (32–256 ASCII characters, letters, digits, `-` and `_`) is also supported. To generate a custom token, use `openssl rand -hex 32` (64 hexadecimal characters). Copy a new token when it is shown after saving. Only its SHA-256 digest is stored; existing tokens cannot be recovered. Choose **Keep existing token** to edit other settings without rotation. Rotating a token immediately invalidates its predecessor. Existing signals remain public until enabled.

```sh
curl --fail -X POST https://echo.example.com/ping/5dced0e2-0697-4d88-909a-4f5c11f940e6 \
  -H "Authorization: Bearer ${ECHO_TOKEN}"
```

Missing or invalid credentials return HTTP 401 without recording a ping or changing the signal's deadline. Unknown signals return 404. Use HTTPS outside local development. Tokens are not accepted in query parameters. Custom tokens must be generated with a cryptographically secure random generator; minimum length is not a guarantee of entropy.

## Scheduled job example

```sh
#!/bin/sh
set -eu
# Set PING_URL to the copied ping URL.
if /usr/local/bin/backup; then
    curl --fail --silent --show-error -X POST "$PING_URL"
else
    curl --fail --silent --show-error -X POST "$PING_URL/fail"
    exit 1
fi
```

For secured signals, add the signal bearer header to both requests. Do not place credentials in the URL. API tokens are not ping credentials.

## Description and labels

Add an optional description (up to 2048 characters) and up to 32 key/value labels to a signal. Labels are case-sensitive; keys use 1–64 ASCII letters, digits, underscores, hyphens or dots. Values are strings of up to 256 characters without control characters; empty values are allowed. Keys must be unique. Labels and descriptions are not secrets or access-control rules. Group ownership still determines access.

Select the tag icon beside a signal name to see its labels. The number shows how many labels the signal has. On the dashboard, select a label to filter by that exact key and value. You can also choose a label from **All labels**. Select **Clear label filter** (×) to keep your search and status selection while removing the label. Search includes descriptions and labels, and combines with the status and label filters across all accessible signals.

Press **/** to focus search. Press **Escape** in the search field to clear the filters. Select a column heading to sort matching rows before pagination. Select it again to reverse the order. On small screens, use **Sort by**. Press **Ctrl+K** or **⌘K** to search navigation links, groups and resources from the current workspace.

Open **Table view** to change density, hide optional columns, save a named view or copy a filtered link. Named views store filters and sort order in this browser for the current account and dashboard. Shared links include search terms, status, label and sort order. Check those values before sharing. Recipients see only signals they can access.

Open a group’s **Signals** page and choose **Select** to change several signals. Selection applies to the current page and suspends live refresh. Changing the page, filters or sort order clears the selection. Select paused signals to resume them or unpaused signals to pause them. Review the names before confirming. Each signal is updated independently. If some changes fail, check the listed signals before retrying.

**Assign receiver** preserves existing assignments and mute settings. **Move** requires manager access to both groups. Choose destination receivers carefully. Moving removes source group assignments and their queued deliveries while preserving global assignments. Configuration-managed signals cannot be moved or reassigned here.

The dashboard displays 25 matching signals per page by default; search, labels and status counts cover all accessible signals. Choose 10, 25, 50 or 100 rows in the compact pagination footer. The browser remembers the page-size preference across resource tables. The All groups view includes a linked Group column. Receiver assignments appear as compact icons; hover or focus an icon to see the receiver name. Receiver names remain searchable. The signal editor shows selectable receiver rows with names and global ownership labels. Use the copy action to copy a signal’s ping URL, or select its name to view the full URL and activity.

Descriptions and labels are also available as `.Description` and `.Labels` in notification title and body templates. Changes apply to subsequent delivery attempts, including queued notifications, and survive moves between groups.

## Pause and resume monitoring

Members and managers can pause a signal from its detail page. Choose one hour, 24 hours, until the next accepted ping, or until manually resumed. The dashboard has a separate Paused filter. Unlike receiver muting, pausing suspends both schedule and maximum-runtime deadlines and cancels pending notifications for this signal. An already leased send may finish before pausing commits. Manual retries are unavailable while paused.

Reports still require the signal's normal credentials. Starts and actual execution completions remain in execution history; ordinary reports remain in Activity. Manual and timed pauses suppress health transitions and notifications. In next-ping mode, the first accepted new start or completion resumes monitoring **before** applying that report. Invalid or duplicate reports do not resume a next-ping pause. A failure that resumes monitoring can immediately mark the signal Missing.

```mermaid
flowchart TB
    A[Waiting, Active or Missing] --> P[Pause monitoring]
    P --> S[Paused: retain reports, suspend alerts and deadlines]
    S --> R{Resume condition met?}
    R -->|No| S
    R -->|Manual, timer or next accepted ping| N[Restart monitoring]
    N --> W{Previously armed or report received?}
    W -->|No| B[Waiting]
    W -->|Yes| C[Active with fresh schedule deadline]
```

Resumption does not fabricate a successful ping or send a restoration notification. A previously armed signal gets a new interval from resumption or the next cron occurrence. A never-armed signal without reports returns to Waiting. Running executions keep their remaining runtime budget: their deadlines move forward by the time they spent paused. Measured execution duration still reflects actual wall-clock time. Timed pauses resume from their stored deadline even after a worker restart. A previous outage closes when pausing, without declaring a successful job. Availability excludes paused intervals, including partially paused days. Completed pause intervals are retained according to the history policy. Pause and resume operations are recorded in Activity and do not change ping aliases, credentials or receiver assignments. Signal edits preserve the pause. API reads expose `status: paused` and `pause_mode` (with `pause_until` for timed pauses); controls are browser-only.

![Paused certificate renewal signal with a resume action](/assets/screenshots/signal-paused.png)

## Temporarily mute notifications

Select a receiver icon on the dashboard to open its notification switch. Enabled receivers display their normal icon; muted receivers appear gray with a slash. Hover or focus to read the receiver name and state. Viewers can inspect the state but cannot change it. Members, managers and instance administrators can mute an assigned receiver for the signal. In the editor, select the receiver and use its Mute checkbox to save the same state. Removing the assignment is different from muting it.

Muting does not stop monitoring, change the signal's status, or mute the receiver for any other signal (including global receivers). It cancels pending deliveries and retries for that assignment, retaining history. A claimed delivery may still reach its destination after muting commits, but its acknowledgement cannot overwrite the cancelled history. Unmuting resumes future transitions without replaying missed events. A transfer preserves the mute state of retained global receivers; newly assigned destination receivers are enabled.

The dashboard shows elapsed ping time using up to two units (for example `15s ago` or `1m 12s ago`), with the exact timestamp available on hover. Click a signal row or its name to open the overview. Group links open the group dashboard; labels, receiver controls and action buttons keep their own behavior.

## History and receivers

The signal history records pings and lifecycle transitions independently of receiver notification preferences. Select group or global receivers in the signal editor. See [Receivers](receiver.md) and [Groups and permissions](groups.md).

## Signal overview and history

Select a signal name to open its detail page. Every tab shows the current status, last ping and next expected ping. Hover over a relative time or focus it with the keyboard to see the exact UTC timestamp.

The overview shows the schedule, grace period, receivers and availability for the configured window (30 days by default). Before the first ping, the ping URL appears first. Click the full ping URL to copy it. If a custom alias is configured, expand **Permanent ping URL** to copy the immutable address. Select a receiver to inspect its configuration. Each receiver shows which notifications it receives or whether it is muted for this signal.

Each daily bar covers a rolling 24-hour interval. Green means no recorded downtime in the measured portion, red means downtime, and gray means no coverage. Time before monitoring starts or outside retained history is excluded rather than counted as uptime.

The timeline includes monitoring starts, successful reports, explicit failures, missing transitions with reasons, recovery duration and notification delivery details. Repeated failure reports do not create duplicate missing transitions or notifications. See [History and availability](history.md) for timeline filters, pagination and retries, and [Maintenance](../administration/maintenance.md) for retention.

![Signal overview showing health, schedule, receivers, ping URLs and availability](/assets/screenshots/signal-overview.png)
