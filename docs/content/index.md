# Echo

Echo is a self-hosted dead man's switch for scheduled jobs, scripts, backups and monitoring systems. It expects periodic pings and sends notifications when a signal goes missing or is restored.

![Signals dashboard with active, running, missing, waiting and paused signals](/assets/dashboard.png)

## How it works

1. Create a group and a signal with an interval or cron schedule.
2. Assign one or more notification receivers.
3. Send a ping after a successful job, or append `/fail` to report a failure immediately.
4. Echo records transitions and notifies the configured receivers.

Echo uses PostgreSQL for durable schedules, history, notification delivery and authentication. Multiple replicas share the database; one elected scheduler handles monitoring, and dispatchers share notification delivery.

## Features

- Interval and timezone-aware cron schedules with configurable grace periods.
- Permanent ping URLs, optional readable aliases and signal bearer authentication.
- Webhook and SMTP receivers with custom templates, optional signing and per-event notification preferences.
- Group isolation, global receivers and encrypted reusable secrets.
- Local authentication, OIDC and trusted-proxy authentication (see [Authentication](administration/authentication.md)).
- Personal, group and instance API tokens with a versioned JSON API.
- Separate health, readiness and Prometheus metrics endpoints.

## Start here

- [Getting started](getting-started.md): run Echo and create your first signal.
- [Signals](guides/signal.md): scheduling, successful pings and failure reporting.
- [Deployment](administration/deployment.md): Docker Compose, Kubernetes and multiple replicas.
- [History and availability](guides/history.md): investigate missed signals and notification attempts.
- [Authentication](administration/authentication.md): configure local accounts, OIDC or a trusted proxy.
- [REST API](reference/api.md): manage Echo programmatically.

Echo is designed for self-hosting. Review the [configuration](administration/configuration.md) and [authentication](administration/authentication.md) before exposing a deployment to other users.
