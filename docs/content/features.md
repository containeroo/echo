# Features

## Signal monitoring

See [Signals](guides/signal.md) for schedules, ping endpoints, authentication and monitoring controls.

| Feature                  | Description                                                                                       |
| ------------------------ | ------------------------------------------------------------------------------------------------- |
| Interval schedules       | Expect recurring check-ins relative to the last accepted schedule report.                         |
| Cron schedules           | Use five-field expressions with a selected timezone and daylight-saving-aware scheduling.         |
| Grace periods            | Allow configurable tolerance for late check-ins.                                                  |
| Cron preview             | Inspect upcoming occurrences and deadlines, with readable descriptions of common expressions.     |
| Immediate activation     | Arm a new signal without waiting for its first report.                                            |
| Health monitoring        | Track Waiting, Active, Missing and Paused states.                                                 |
| Explicit failure reports | Mark a job as failed without waiting for its schedule deadline.                                   |
| Recovery detection       | Record recovery and notify eligible receivers when a signal is restored.                          |
| Permanent ping URLs      | Integrate using immutable UUID-based addresses.                                                   |
| Custom aliases           | Use globally unique, human-readable ping URLs.                                                    |
| Ping authentication      | Protect report endpoints with optional signal-specific bearer tokens.                             |
| GET and POST reports     | Use simple HTTP requests from scripts and monitoring systems; POST is recommended.                |
| Descriptions and labels  | Organize and filter signals with text and key/value metadata.                                     |
| Pause and resume         | Suspend monitoring manually, for a fixed duration or until the next accepted start or completion. |
| Notification muting      | Temporarily mute an individual receiver assignment without suspending monitoring.                 |
| Dashboard controls       | Search and filter signals by status, text and labels, inspect deadlines and copy ping URLs.       |

## Execution monitoring

See [Execution monitoring](guides/signal.md#execution-monitoring) and [Optional failure messages](guides/signal.md#optional-failure-messages) for report examples.

| Feature                                           | Description                                                                                                                |
| ------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------- |
| Execution start                                   | Open an execution with a start report; success-only jobs do not need to change.                                            |
| Execution completion                              | Close a run with a success or failure report.                                                                              |
| Numeric exit codes                                | Report successful exit code 0 or failure codes 1–255.                                                                      |
| Runtime tracking                                  | Measure elapsed server-side time between start and completion.                                                             |
| Concurrent executions                             | Correlate overlapping runs using explicit UUID run IDs.                                                                    |
| Duplicate-report protection                       | Ignore repeated start or terminal reports for retained correlated execution IDs.                                           |
| Start-based scheduling                            | Monitor the next expected start independently of earlier running executions.                                               |
| Runtime warnings                                  | Notify on unusually slow executions without changing signal health or counting downtime.                                   |
| Runtime degradation                               | Opt-in rolling-median detection of slower successful executions, consecutive-anomaly alerts, recovery and chart baselines. |
| Maximum runtime                                   | Mark an execution timed out and its signal Missing when its hard deadline expires.                                         |
| Heartbeat monitoring                              | Detect stalled executions when liveness reports stop.                                                                      |
| [Custom metrics](guides/signal.md#custom-metrics) | Chart numeric results and alert on consecutive threshold violations.                                                       |
| Progress monitoring                               | Detect lack of progress even when heartbeat reports continue.                                                              |
| Progress messages                                 | Retain the latest nonempty optional progress message on a run.                                                             |
| Failure diagnostics                               | Opt in to storing bounded plain-text messages from failed POST reports.                                                    |
| Success summaries                                 | Opt in to storing bounded plain-text messages from explicit successful `/0` POST reports.                                  |
| Execution history                                 | Inspect running and terminal executions, outcomes, timings and diagnostics.                                                |
| Execution statistics                              | Inspect success rates, runtime charts, averages, median, p95, minimum and maximum over selected windows.                   |

Diagnostic text is limited to 2048 UTF-8 bytes per supported report. Echo ignores plain-text bodies on ordinary pings, and Echo does not automatically collect stdout or stderr. Heartbeat and progress monitoring require explicit run IDs; neither advances the signal schedule. Duplicate protection is limited to retained execution records, not arbitrary unkeyed pings.

## Notifications and integrations

See [Receivers](guides/receiver.md), [Notification templates](guides/notification-templates.md) and [Operations](administration/operations.md) for delivery behavior and configuration.

| Feature                       | Description                                                                                                                            |
| ----------------------------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| Webhook receivers             | Configure destination URLs, HTTP methods, headers and message bodies.                                                                  |
| Email receivers               | Send SMTP messages with optional authentication and TLS.                                                                               |
| Integration presets           | Use built-in presets for Slack Bot, Slack Incoming Webhook, Discord, Microsoft Teams, ntfy and Gotify, plus generic webhook and email. |
| Custom notification templates | Render titles and bodies with Go templates and helper functions.                                                                       |
| Custom presets                | Supply reusable notification presets from deployment-managed template directories.                                                     |
| Template variables            | Define configurable text, color, numeric, boolean and selection fields in presets.                                                     |
| Notification preferences      | Select Missing, Restored or both; runtime warnings use the Missing preference.                                                         |
| Response validation           | Require accepted HTTP status codes and optional text or typed JSON body matches.                                                       |
| Webhook signing               | Authenticate outgoing requests with optional HMAC-SHA256 signatures.                                                                   |
| Receiver testing              | Send an explicitly marked test notification using saved settings.                                                                      |
| Message previews              | Inspect rendered notifications without sending them.                                                                                   |
| Receiver icons                | Choose embedded or administrator-provided icons, or upload custom images.                                                              |
| Durable delivery queue        | Persist pending deliveries across process restarts.                                                                                    |
| Automatic retries             | Retry failed notifications with configurable capped exponential backoff.                                                               |
| Manual retries                | Let authorized managers or administrators retry eligible exhausted deliveries.                                                         |
| Delivery ordering             | Preserve queued event order per signal/receiver pair, with a manual retry exception.                                                   |
| Idempotency keys              | Send stable webhook delivery identifiers for receiver-side deduplication.                                                              |

Delivery attempts have at-least-once semantics with a bounded retry budget, not guaranteed successful delivery or exactly-once effects.

## History and availability

See [History and availability](guides/history.md), [Signals](guides/signal.md) and [Maintenance](administration/maintenance.md).

| Feature                 | Description                                                                                 |
| ----------------------- | ------------------------------------------------------------------------------------------- |
| Activity timeline       | Inspect pings, failures, warnings, monitoring transitions and notification results.         |
| Availability statistics | View up to 30 days of measured availability, excluding pauses and periods without coverage. |
| Outage duration         | Inspect recorded downtime and recovery duration, subject to retained history.               |
| Searchable diagnostics  | Find retained failure messages and success summaries in Activity.                           |
| Event filtering         | Filter retained history by event type, signal and search text.                              |
| Delivery history        | Inspect notification outcomes and individual completed attempts.                            |
| Cursor pagination       | Browse older history without loading all retained events at once.                           |
| Time-based retention    | Configure history and notification retention independently.                                 |
| Ping count retention    | Bound ordinary ping history per signal through eventual background cleanup.                 |
| Maintenance dashboard   | Inspect housekeeping schedules and results, and request maintenance as an administrator.    |

## Authentication and access control

See [Authentication](administration/authentication.md), [Groups and permissions](guides/groups.md) and [API tokens](guides/api-tokens.md).

| Feature                      | Description                                                                                               |
| ---------------------------- | --------------------------------------------------------------------------------------------------------- |
| Local authentication         | Sign in with built-in accounts and passwords.                                                             |
| OpenID Connect               | Use an external identity provider such as Keycloak.                                                       |
| Trusted-proxy authentication | Accept verified identity headers from configured trusted proxies.                                         |
| Local recovery               | Keep optional local access in external authentication modes.                                              |
| External identity linking    | Link verified external identities to existing local accounts.                                             |
| Registration controls        | Require administrator approval or enable automatic registration, with optional external group allowlists. |
| Group isolation              | Restrict access to signals, receivers, secrets and history by group membership.                           |
| Role-based permissions       | Assign Viewer, Member, Manager and instance administrator access.                                         |
| Global receivers             | Share centrally managed integrations without exposing their private settings to group users.              |
| Signal transfers             | Move a signal between permitted groups while preserving its identity and history.                         |
| Personal API tokens          | Use credentials scoped to a user's current permissions and selected groups.                               |
| Group API tokens             | Use independently managed credentials for group automation.                                               |
| Instance API tokens          | Authorize instance-wide resource automation.                                                              |
| Token scopes                 | Select read-only or read/write permissions, expiration and revocation.                                    |
| Session management           | Manage persisted browser sessions and revoke access.                                                      |
| Account preferences          | Set a display name and use personalized interface settings.                                               |

## Configuration and automation

See [REST API](reference/api.md), [Declarative resource configuration](administration/resource-configuration.md), [Secrets](guides/secrets.md) and [Configuration](administration/configuration.md).

| Feature                   | Description                                                                         |
| ------------------------- | ----------------------------------------------------------------------------------- |
| REST API                  | Manage supported resources programmatically through a versioned JSON API.           |
| OpenAPI contract          | Download the machine-readable API specification.                                    |
| Interactive API reference | Explore operations and test requests against your own Echo instance.                |
| Declarative configuration | Define groups, signals, receivers and secrets in YAML files.                        |
| Atomic reconciliation     | Validate and apply a complete desired configuration in one database transaction.    |
| Configuration reload      | Reload resource definitions explicitly using SIGHUP.                                |
| Managed resources         | Protect file-managed definitions from browser and API edits.                        |
| Resource adoption         | Adopt existing resources using their explicit identities.                           |
| Resource revisions        | Optionally prevent stale replicas from overwriting newer desired settings.          |
| Preset inheritance        | Reuse notification presets and override selected settings in declarative receivers. |
| Reusable secrets          | Reference scoped credentials in supported receiver fields and template variables.   |
| External secret sources   | Resolve deployment-managed credentials from environment variables or mounted files. |
| Encrypted credentials     | Protect stored receiver settings and secret values with AES-256-GCM.                |
| Custom themes             | Customize the interface with built-in or deployment-provided themes.                |
| Runtime configuration     | Configure application options using command-line flags or environment variables.    |

## Deployment and operations

See [Deployment](administration/deployment.md), [Architecture](reference/architecture.md), [Monitoring and metrics](administration/monitoring.md) and [Performance](reference/performance.md).

| Feature                       | Description                                                                                  |
| ----------------------------- | -------------------------------------------------------------------------------------------- |
| Self-hosted                   | Run Echo with PostgreSQL without a separate message broker.                                  |
| Durable persistence           | Store schedules, health, history, authentication and notification work in PostgreSQL.        |
| High availability             | Run multiple Echo replicas against a shared database.                                        |
| Distributed runtime roles     | Deploy server, ingestion, scheduler, dispatcher and maintenance roles independently.         |
| Scheduler failover            | Elect a single active scheduler using PostgreSQL advisory locks.                             |
| Concurrent dispatchers        | Share durable notification work across dispatcher replicas.                                  |
| Durable ping batching         | Batch ordinary eligible success reports and acknowledge them only after commit.              |
| Set-based deadline processing | Process eligible signal transitions in bounded database transactions.                        |
| Overload protection           | Bound queued reports and configure per-process ping rate and concurrency limits.             |
| Prometheus metrics            | Observe application, ingestion, database pool, scheduler, delivery and maintenance activity. |
| Management listener           | Expose separate liveness, readiness and optional metrics endpoints.                          |
| Structured logging            | Use JSON or text logs and optional application access logging.                               |
| Route prefixes                | Host the application beneath a URL subpath.                                                  |
| Automatic housekeeping        | Prune retained history and expired sessions in bounded background batches.                   |
| Container images              | Deploy published Linux amd64 and arm64 images.                                               |
| Deployment examples           | Adapt Docker Compose and combined or distributed Kubernetes manifests.                       |

For a quick introduction, follow [Getting started](getting-started.md). For deployment sizing and benchmark methodology, see [Performance](reference/performance.md).
