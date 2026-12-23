# Go SDK

Echo exports `github.com/containeroo/echo/pkg/protocol` and `github.com/containeroo/echo/pkg/client` for Go integrations. They do not import server state, database code or scheduler logic. The module uses Go 1.27. Pin an Echo release containing these packages. For shell scripts and other executables, use [echoctl](../echoctl/overview.md), which uses the same SDK.

```go
import (
    "context"
    "github.com/containeroo/echo/pkg/client"
    "github.com/containeroo/echo/pkg/protocol"
)

func report(ctx context.Context, pingURL, token string) error {
    api, err := client.New(pingURL, token, client.WithUserAgent("backup/1.0"))
    if err != nil {
        return err
    }
    id := protocol.NewRunID()
    if err := api.Start(ctx, id); err != nil {
        return err
    }
    // Execute the workload here and report its actual exit code.
    return api.Complete(ctx, id, 0, "Backup complete")
}
```

Use `Ping` for ordinary check-ins, `Start` and `Complete` for correlated execution reports, `Heartbeat` for liveness, `Progress` for explicit progress, and `Fail` for failure without an exit code. Clients may be shared across concurrent calls. The client requires HTTPS for non-loopback hosts unless explicitly opted into insecure HTTP, never follows redirects, and bounds each attempt to five seconds by default. It retries eligible reports within a total reporting deadline. Use a signal-scoped token, never a management API token. Server-side settings determine whether diagnostic text is retained.

The server remains authoritative for authentication, persistence and monitoring decisions. The protocol parser accepts legacy uncorrelated reports and uppercase UUIDs; the client requires canonical lowercase IDs for correlated commands. The public protocol and client packages are versioned with the Echo module. See [Signals](../guides/signal.md) for reporting semantics.

## Report measurements

After defining `files_failed` on the signal, replace the completion call above with the following report. Use an empty action for an ordinary ping, a numeric exit code for a completion or `protocol.PathFail` for a failure without an exit code.

```go
return api.ReportMetrics(ctx, "0", id, protocol.Metrics{"files_failed": 0}, "Backup complete")
```

## Retry policy

The default policy allows three additional attempts (four attempts total), each bounded by five seconds, within a 15-second overall deadline. The caller's context may shorten either deadline. Exponential backoff starts with a one-second ceiling and grows to at most ten seconds, with random jitter. `Retry-After` accepts both delay-seconds and HTTP dates; its requested delay is a minimum, with jitter added. A delay that does not fit the remaining deadline is not attempted.

| Failure                                                                                           | Automatic retries                                                              |
| ------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------ |
| HTTP 429, or HTTP 503 with valid `Retry-After`                                                    | All report types: Echo uses these responses for rejection before admission.    |
| HTTP 500, 502, 503 without valid `Retry-After`, 504, transient network errors or attempt timeouts | Correlated starts and terminal reports only, reusing the same run ID and body. |
| Other HTTP statuses, invalid settings, certificate errors or caller cancellation                  | None.                                                                          |

Ordinary pings and uncorrelated failures can have duplicate effects after an ambiguous failure. Heartbeat and progress retries can also incorrectly advance deadlines. Do not automatically replay these reports after an uncertain outcome. The explicit-overload policy assumes that proxies preserve Echo's rejection semantics rather than synthesizing 429 or 503 with `Retry-After` after a request has been admitted. Correlated duplicate protection is limited to retained execution records; retries are not an exactly-once guarantee. No reports are queued or persisted by the SDK.

```go
api, err := client.New(pingURL, token,
    client.WithRequestTimeout(5*time.Second),
    client.WithMaxRetries(3),
    client.WithRetryInitialDelay(time.Second),
    client.WithRetryMaxDelay(10*time.Second),
    client.WithReportTimeout(15*time.Second),
)
```

Set `WithMaxRetries(0)` to disable application-level retries. The maximum delay caps locally calculated backoff, not a server's `Retry-After` value. HTTP errors are available through `errors.As`:

```go
var response *client.HTTPError
if errors.As(err, &response) {
    // Inspect response.StatusCode and, when response.HasRetryAfter is true,
    // response.RetryAfter. Retryable reports status eligibility, not replay safety.
}
```

Errors do not retain response bodies, credentials or raw request URLs. Context cancellation and deadlines remain inspectable through `errors.Is`.
