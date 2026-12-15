# Echo

Echo is a self-hosted monitoring platform for scheduled jobs, backups, scripts and recurring processes. It combines dead man's switch monitoring with execution tracking, runtime warnings, heartbeat and progress monitoring, failure diagnostics and reliable notifications.

![Signals dashboard with active, running, missing, waiting and paused signals](/assets/dashboard.png)

## How it works

1. Create a group and a signal with an interval or cron schedule.
2. Assign one or more notification receivers.
3. Send a ping after a successful job, or append `/fail` to report a failure immediately.
4. Echo records transitions and notifies the configured receivers.

Echo uses PostgreSQL for durable schedules, history, notification delivery and authentication. Multiple replicas share the database; one elected scheduler handles monitoring, and dispatchers share notification delivery.

## Features

Monitor schedules and individual executions, detect stalled jobs, retain diagnostic messages, and send reliable notifications. Manage resources through the browser, REST API or declarative YAML. See the [complete feature list](features.md) and [Performance](reference/performance.md) for benchmark results and tuning guidance.

## Start here

- [Getting started](getting-started.md): run Echo and create your first signal.
- [Signals](guides/signal.md): scheduling, successful pings and failure reporting.
- [Deployment](administration/deployment.md): Docker Compose, Kubernetes and multiple replicas.
- [History and availability](guides/history.md): investigate missed signals and notification attempts.
- [Authentication](administration/authentication.md): configure local accounts, OIDC or a trusted proxy.
- [echoctl](echoctl/overview.md): monitor commands and manage resources from the command line.
- [REST API](reference/api.md): manage Echo programmatically.

Echo is designed for self-hosting. Review the [configuration](administration/configuration.md) and [authentication](administration/authentication.md) before exposing a deployment to other users.
