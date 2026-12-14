# Go SDK

Echo exports `github.com/containeroo/echo/pkg/protocol` and `github.com/containeroo/echo/pkg/client` for Go integrations. They do not import server state, database code or scheduler logic. The module uses Go 1.27. Pin an Echo release containing these packages.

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

Use `Ping` for ordinary check-ins, `Start` and `Complete` for correlated execution reports, `Heartbeat` for liveness, `Progress` for explicit progress, and `Fail` for failure without an exit code. Clients may be shared across concurrent calls. The client requires HTTPS for non-loopback hosts unless explicitly opted into insecure HTTP, never follows redirects, and bounds each request to five seconds by default. It does not automatically retry reports. Use a signal-scoped token, never a management API token. Server-side settings determine whether diagnostic text is retained.

The server remains authoritative for authentication, persistence and monitoring decisions. The protocol parser accepts legacy uncorrelated reports and uppercase UUIDs; the client requires canonical lowercase IDs for correlated commands. The public protocol and client packages are versioned with the Echo module. See [Signals](../guides/signal.md) for reporting semantics.
