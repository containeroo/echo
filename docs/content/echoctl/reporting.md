# Reporting and execution monitoring

Install [echoctl](overview.md) and create a [signal](../guides/signal.md) before using the reporting commands.

## Monitor a command

```sh
export ECHOCTL__PING_URL=https://echo.example.com/ping/postgres-backup
export ECHOCTL__PING_TOKEN="$(cat /run/secrets/echo-ping-token)"

echoctl run -- /usr/local/bin/backup.sh
```

Omit the token for an unsecured signal. Use the base ping URL copied from Echo, including any configured route prefix. Do not append an action, query string or credentials to the URL. HTTPS is required for non-loopback hosts unless `--allow-insecure-http` is explicitly enabled. Use that option only on trusted network paths. The token must be the signal's own token (32–256 URL-safe ASCII characters), not a REST API token.

`run` generates a fresh UUIDv7, sends a start report, runs the executable directly with the arguments after `--`, and sends its numeric exit code with the same UUID. The wrapper preserves the actual child exit status and reports it to Echo, forwards standard input/output/error, and forwards SIGINT and SIGTERM to the direct child. Echoctl exits with the workload status (including 126 for a command that cannot start, 127 for a missing executable and 128 plus the signal number for signal termination). Other CLI errors return status 1. Termination during the start report cancels that request and skips launching the command; echoctl still attempts a bounded completion report. It does not manage a process tree or act as an init system. Reporting failures are written to stderr; they do not prevent the command from running or change the reported workload outcome. Each report is bounded by the overall report timeout (15s by default), including attempts and retry delays, so unavailable Echo may delay start and return by up to one report timeout each. Invalid local configuration is rejected before executing the command. Eligible reports are retried automatically; reports are never queued or persisted locally. A failed output copy is diagnosed when returned by the process wait operation, without changing the reported workload status. The child inherits the calling environment, with `ECHOCTL__RUN_ID` set to the generated UUID; connection flags supplied on the command line are not copied into its environment. If the child uses manual reporting commands, configure the connection through environment variables and avoid conflicting command-line overrides.

### Execution heartbeats and progress

```sh
echoctl run --heartbeat-interval 30s -- /usr/local/bin/backup.sh
```

Automatic heartbeats are disabled by default. Choose an interval comfortably shorter than the signal's heartbeat timeout, allowing for HTTP latency, retry delays and temporary failures. Heartbeats start after a successful start report and child startup, never overlap, and are canceled and joined before completion is reported. Failed heartbeat requests do not stop the child; their count and latest error are printed when the child exits. If the start report fails, automatic heartbeats are skipped, but the command and final completion report still run.

A heartbeat only reports process liveness; it does not extend the maximum runtime or progress deadline, nor does it update the signal's schedule. To report actual progress from the wrapped script, use the inherited run ID and connection settings supplied through environment variables:

```sh
echoctl progress --message 'Archive compressed'
echoctl progress --message 'Upload completed'
```

Progress renews both progress and heartbeat deadlines. Do not report progress automatically merely because a process is alive. Echo evaluates all timeouts and runtime warnings on the server.

### Success summaries

```sh
echoctl run --success-message 'Backup completed' -- /usr/local/bin/backup.sh
```

The optional static summary is sent only on exit code zero. For a dynamically generated summary, use the manual start and completion workflow below instead of wrapping the command with `run`, then send `echoctl success --run-id "$RID" --message "$summary"`. Enable **Store execution summaries** on the signal in Echo. Messages are bounded to 2048 UTF-8 bytes; stdout is never captured automatically. Avoid including secrets in summaries or progress messages.

### Failure diagnostics

```sh
echoctl run --capture-stderr -- /usr/local/bin/backup.sh
```

When explicitly enabled, echoctl retains the last 2048 bytes of stderr, removes invalid UTF-8 and control characters other than normal text whitespace, and reports the resulting text only on failure. Child stderr is still streamed to the terminal or caller. Enable failure messages on the signal in Echo to retain and deliver the diagnostic. Captured output may contain credentials or personal information; echoctl does not automatically redact secrets. Do not enable capture for workloads that print sensitive information.

After the direct child exits, echoctl waits briefly for inherited output pipes to close. Background descendants that keep those pipes open may have their remaining output truncated; echoctl reports the output-drain failure without changing the direct child's exit status.

## Commands

| Command                   | Purpose                                           |
| ------------------------- | ------------------------------------------------- |
| `run -- COMMAND [ARG...]` | Monitor a command and preserve its exit code      |
| `ping`                    | Send an ordinary signal heartbeat                 |
| `heartbeat --run-id UUID` | Renew liveness for a running execution            |
| `progress --run-id UUID`  | Report explicit execution progress                |
| `start`                   | Start an execution and print its UUID to stdout   |
| `success --run-id UUID`   | Complete an execution with exit code zero         |
| `fail [--run-id UUID]`    | Report an explicit failure, optionally correlated |
| `--help`                  | Show root or subcommand help                      |
| `--version`               | Print the CLI version                             |

Manual commands return a nonzero CLI exit status when a report fails. `start` accepts an optional caller-provided `--run-id`; otherwise it generates a new UUIDv7. Always reuse the same UUID when completing a manually started execution. Supply your own run ID when you need to recover from a failed stdout write after an accepted start. Explicit IDs must use canonical lowercase UUID notation. `fail` without an ID is an uncorrelated explicit failure report and can affect an implicit execution, so provide the ID when monitoring a specific run.

```sh
RID=$(echoctl start) || exit 1
# Run your workload, then report one of the following outcomes:
echoctl success --run-id "$RID" --message 'Backup complete'
# or:
echoctl fail --run-id "$RID" --exit-code 2 --message 'Backup failed'
```

Use `echoctl run` instead of manual reporting unless the script needs explicit control over the execution lifecycle. The `fail` command's optional `--exit-code` describes the reported workload, not the CLI exit status; when omitted or zero, it uses Echo's explicit failure endpoint. `--message` accepts up to 2048 bytes of plain UTF-8 text. Avoid passing sensitive data in command-line arguments.

### Connection flags

| Flag                    | Environment variable           | Default                           |
| ----------------------- | ------------------------------ | --------------------------------- |
| `--ping-url`            | `ECHOCTL__PING_URL`            | Required                          |
| `--ping-token`          | `ECHOCTL__PING_TOKEN`          | Empty                             |
| `--request-timeout`     | `ECHOCTL__REQUEST_TIMEOUT`     | `5s` (per attempt)                |
| `--max-retries`         | `ECHOCTL__MAX_RETRIES`         | `3` (additional attempts)         |
| `--retry-initial-delay` | `ECHOCTL__RETRY_INITIAL_DELAY` | `1s`                              |
| `--retry-max-delay`     | `ECHOCTL__RETRY_MAX_DELAY`     | `10s`                             |
| `--report-timeout`      | `ECHOCTL__REPORT_TIMEOUT`      | `15s` (total per report)          |
| `--allow-insecure-http` | `ECHOCTL__ALLOW_INSECURE_HTTP` | `false`                           |
| `--run-id`              | `ECHOCTL__RUN_ID`              | Empty (manual reporting commands) |
| `--capture-stderr`      | `ECHOCTL__CAPTURE_STDERR`      | `false` (run only)                |
| `--heartbeat-interval`  | `ECHOCTL__HEARTBEAT_INTERVAL`  | `0s` (run only)                   |
| `--success-message`     | `ECHOCTL__SUCCESS_MESSAGE`     | Empty (run only)                  |
| `--message`             | `ECHOCTL__MESSAGE`             | Empty (success, fail, progress)   |

### Retries

Echoctl uses the retry policy of Echo's Go SDK. HTTP 429 and HTTP 503 with valid `Retry-After` are retried for all report types when they indicate rejection before admission. Other transient server or network failures are retried only for correlated starts and terminal reports. Uncorrelated pings, failures, heartbeats and progress updates are not replayed after ambiguous failures. Authentication errors, invalid reports, certificate failures and cancellation are not retried. Proxies must preserve Echo's overload rejection semantics; a proxy-generated overload response after admission is not proof that the report failed to commit.

```sh
echoctl ping --max-retries 3 --report-timeout 15s
echoctl run --max-retries 0 -- /usr/local/bin/backup.sh
```

Backoff uses jitter and respects `Retry-After` as a minimum, even if it exceeds the configured maximum local delay. If it exceeds the remaining report budget, the client returns the last error. A failed manual command exits with status 1. A wrapped command retains its own exit status even when reporting fails. Exhausted reporting failures and startup errors are printed; ordinary nonzero child exit statuses are not printed again. The deadline bounds each report, not the workload runtime. Set `--max-retries 0` to disable retries. Choose report timeouts and heartbeat intervals with the server's execution deadlines in mind.

## Reporting protocol

Echoctl uses the POST `/ping/<id>`, `/ping/<id>/start?rid=<uuid>`, `/ping/<id>/<exit-code>?rid=<uuid>`, `/ping/<id>/fail`, `/ping/<id>/heartbeat?rid=<uuid>` and `/ping/<id>/progress?rid=<uuid>` protocol. It sends `User-Agent: echoctl/VERSION` (for example, `echoctl/1.2.3` or `echoctl/dev`), does not follow redirects and does not send administrative API credentials. Use an Echo version supporting execution health monitoring and success summaries. See [Signals](../guides/signal.md) for server-side reporting semantics and the [Go SDK](../reference/go-sdk.md) for the shared client implementation.
