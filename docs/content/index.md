# Echo

Echo monitors scheduled jobs, backups and scripts on your own server. It alerts you when a job misses its deadline, reports a failure or stops sending heartbeats.

![Signals dashboard with active, running, missing, waiting and paused signals](/assets/screenshots/dashboard.png)

## How it works

1. Create a group and a signal with an interval or cron schedule.
2. Assign one or more notification receivers.
3. Send a ping after a successful job, or append `/fail` to report a failure immediately.
4. Echo records transitions and notifies the configured receivers.

Echo stores schedules, history, notifications and authentication data in PostgreSQL. Replicas share one database, elect one scheduler and split notification delivery across dispatchers.

See [Features](features.md) for monitoring and configuration options, and [Performance](reference/performance.md) for benchmarks and tuning.

## Start here

- [Getting started](getting-started.md): run Echo and create your first signal.
- [Signals](guides/signal.md): scheduling, successful pings and failure reporting.
- [Sharing and public status pages](guides/sharing.md) covers visibility, badges and revoking links.
- [Deployment](administration/deployment.md): Docker Compose, Kubernetes and multiple replicas.
- [History and availability](guides/history.md): investigate missed signals and notification attempts.
- [Authentication](administration/authentication.md): configure local accounts, OIDC or a trusted proxy.
- [User management](administration/users.md) covers local accounts, identity approval and administrator access.
- [echoctl](echoctl/overview.md): monitor commands and manage resources from the command line.
- [REST API](reference/api.md): manage Echo programmatically.

Review the [configuration](administration/configuration.md) and [authentication](administration/authentication.md) before exposing a deployment to other users.
