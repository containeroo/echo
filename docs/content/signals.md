# Signals

A signal belongs to one group and monitors a periodic activity. Its generated UUID is permanent.

## Schedules

Interval schedules measure time from the latest ping (or start when tracking executions), or from arming until the first report. Cron schedules follow five-field expressions in the selected timezone. The grace period begins at the scheduled time. Use Go durations such as `15m`, `24h` or `168h`.

| Cron           | Meaning            |
| -------------- | ------------------ |
| `*/15 * * * *` | Every quarter hour |
| `0 8 * * 1`    | Monday at 08:00    |
| `0 2 * * *`    | Daily at 02:00     |

The cron editor automatically previews the next three scheduled pings and their deadlines, including the configured grace period. The preview uses the same timezone and cron parser as the scheduler, including daylight-saving transitions. It describes common cron patterns in plain language and shows the exact expression for more complex schedules. Refresh manually using the icon in the preview header. These are hypothetical future occurrences, not a change to the saved signal or its current deadline.

New signals remain Waiting until the first ping unless **Save and start now** is selected.

## Signal states

| State   | Meaning                                                                                                                               |
| ------- | ------------------------------------------------------------------------------------------------------------------------------------- |
| Waiting | The signal is not armed and has not received its first ping.                                                                          |
| Active  | The signal is armed and the expected deadline plus grace period has not expired.                                                      |
| Missing | A failure was reported explicitly, a runtime limit was exceeded, or the expected deadline plus grace period expired without a report. |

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

## Execution monitoring

Start pings are optional. Existing success-only jobs do not need to change. Each start opens an execution and each completion closes it. Runtime is measured on the server, between receipt of the start and receipt of the completion.

| Path                                    | Meaning                                           |
| --------------------------------------- | ------------------------------------------------- |
| `/ping/{id}/start`                      | Start a run                                       |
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

### Maximum runtime and scheduling

Set **Maximum runtime** independently of grace, e.g. `2h`. Empty or `0s` disables runtime deadlines. The limit is captured when each run starts, so editing it affects future runs, not already-running executions. With runtime monitoring enabled, every unfinished execution has its own deadline, including when the signal is already Missing. A completion after timeout does not replace the recorded timeout. The scheduler wakes when the next schedule or run deadline changes; it does not poll.

For start-based monitoring, a start satisfies the scheduled check-in and advances the next expected start. A matching completion updates the last successful ping but does not advance that start-based schedule. The next expected start is still monitored while earlier executions run, allowing overlapping jobs. Without a start, successful completion retains the original success-only scheduling behavior.

Running and Late (within grace) are activity indicators, independent of the Waiting, Active and Missing health states. A start never restores an outage. A successful correlated run restores a Missing signal only if it started after the latest failure and the next expected check-in has not already expired. An older concurrent success cannot conceal a newer failure. An uncorrelated success-only report retains its existing recovery semantics.

### Execution history and statistics

Open the signal details to see running executions, completion times, runtime, numeric exit codes, outcomes and run IDs. The elapsed counter updates locally; reload the details to retrieve new outcomes. The dashboard refreshes its status snapshots automatically. Select 24h, 7d or 30d for the execution history and aggregate statistics. The table shows up to 100 rows with running executions first; the chart shows the latest 60 measured completions. Statistics cover every retained terminal execution in the selected window, not only displayed rows. The success rate includes failed and timed-out runs; average, median, p95, minimum and maximum runtime exclude timeouts and reports without starts. Existing historical pings are not reconstructed into runs.

Completed executions follow the existing history retention policy. Active executions are never deleted by retention; set a maximum runtime to avoid indefinitely open runs. No request body or process output is retained by these endpoints.

## Custom ping URLs

The permanent generated UUID URL always works. New signals created in the browser enable **Use ping alias** by default and suggest a **Ping alias** based on the name. Automatically generated aliases receive numeric suffixes when necessary; an explicitly entered duplicate is rejected. Disable the switch to use only the UUID. Existing signals keep their saved alias settings. Enabling an alias on a signal without one suggests its name; saving an existing signal requires an available alias. REST API alias semantics remain unchanged. The custom alias provides a globally unique readable URL, such as `/ping/nightly-backup`. Names accept 1–32 lowercase ASCII letters, digits and hyphens, starting and ending with a letter or digit. Both addresses share the same bearer-token requirement, schedule and history and are preserved when moving a signal to another group. The dashboard copies the custom URL when enabled. Changing or removing an alias stops accepting its previous URL; released names can be used by other signals, so update old ping clients before releasing a name. Use the permanent UUID for integrations that must never change. Enable bearer authentication for predictable custom names.

## Ping authentication

Enable **Require authentication** when creating or editing a signal. Echo generates a random 256-bit token by default; a custom high-entropy URL-safe token (32–256 characters, letters, digits, `-` and `_`) is also supported. Copy a new token when it is shown after saving. Only its SHA-256 digest is stored; existing tokens cannot be recovered. Choose **Keep existing token** to edit other settings without rotation. Rotating a token immediately invalidates its predecessor. Existing signals remain public until enabled.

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

The dashboard shows descriptions and label chips beneath the signal name. Search includes both fields. Click a label or select it from the label filter to match that exact key/value pair; the status and text filters combine with it. These filters operate on all accessible dashboard records, not on a separate global label catalog. The dashboard displays 25 matching signals per page by default; search, labels and status counts cover all accessible signals. Choose 10, 25, 50 or 100 rows in the compact pagination footer. The browser remembers the page-size preference across resource tables. The All groups view includes a linked Group column. Receiver assignments appear as compact icons; hover or focus an icon to see the receiver name. Receiver names remain searchable. The signal editor shows selectable receiver rows with names and global ownership labels. Use the copy action to copy a signal’s ping URL, or select its name to view the full URL and activity.

Descriptions and labels are also available as `.Description` and `.Labels` in notification title and body templates. Changes apply to subsequent delivery attempts, including queued notifications, and survive moves between groups.

## Temporarily mute notifications

Select a receiver icon on the dashboard to open its notification switch. Enabled receivers display their normal icon; muted receivers appear gray with a slash. Hover or focus to read the receiver name and state. Viewers can inspect the state but cannot change it. Members, managers and instance administrators can mute an assigned receiver for the signal. In the editor, select the receiver and use its Mute checkbox to save the same state. Removing the assignment is different from muting it.

Muting does not stop monitoring, change the signal's status, or mute the receiver for any other signal (including global receivers). It cancels pending deliveries and retries for that assignment, retaining history. A delivery already in flight may finish before muting commits. Unmuting resumes future transitions without replaying missed events. A transfer preserves the mute state of retained global receivers; newly assigned destination receivers are enabled.

The dashboard shows elapsed ping time using up to two units (for example `15s ago` or `1m 12s ago`), with the exact timestamp available on hover. The signal name opens its overview and the group name opens the group dashboard.

## History and receivers

The signal history records pings and lifecycle transitions independently of receiver notification preferences. Select group or global receivers in the signal editor. See [Receivers](receivers.md) and [Groups and permissions](groups.md).

## Signal overview and history

Select a signal name to open its detail page. The overview shows current status, last ping, next expected ping, schedule, grace period, receiver assignments and up to 30 days of measured availability. Click the full ping URL to copy it; if a custom alias is configured, expand **Permanent ping URL** to copy the immutable address. Receiver names link to their entries on the group Receivers page. The daily bars are rolling 24-hour intervals: green means no recorded downtime in the measured portion, red means downtime, and gray means no coverage. Time before monitoring starts or outside retained history is excluded rather than counted as uptime.

The timeline includes monitoring starts, successful reports, explicit failures, missing transitions with reasons, recovery duration and notification delivery details. Repeated failure reports do not create duplicate missing transitions or notifications. See [History and availability](history.md) for timeline filters, pagination and retries, and [Maintenance](maintenance.md) for retention.
