# Architecture

Echo is a Go application with embedded HTML templates, CSS, JavaScript and service logos. PostgreSQL stores all durable application state, including receiver-owned uploaded images. The `icons` package embeds the built-in catalog; startup loads optional additional SVGs into an immutable catalog shared by validation and presentation. The catalog exposes identifiers, labels and bytes; HTML templates render all artwork as image elements. SVGs are structurally validated, not sanitized, and served with sandboxed CSP and attachment disposition. A separate authenticated image endpoint reads only image bytes and checks current receiver access. Regular receiver and signal queries never load the image content. The browser UI and JSON API share the signal application service. The service owns input validation and reporting metrics; the PostgreSQL repository owns transactions and scoped persistence. The signal domain derives health from persisted observations, and the HTTP presentation layer converts execution measurements into SVG chart coordinates. HTTP handlers depend on the application capabilities they consume, not on persistence-only credential resolution. Receiver metadata is a distinct type that cannot carry settings, signing keys or upload bytes. REST handlers receive metadata and mutation operations, not editable receiver or secret-value reads. Bootstrap loads and validates one notification preset catalog before declarative provisioning and HTTP setup. The configuration loader resolves receiver overrides and local template files into complete existing receiver models before reconciliation; delivery only reads persisted settings. Themes are loaded before constructing the HTTP pages. Single-resource reads reuse the authorization predicates of their list queries.

Signal identifiers and their database foreign keys use native PostgreSQL UUIDs (16 bytes rather than 36-character strings). The public API and Go domain models retain canonical UUID strings, and aliases remain text. Only canonical UUID-shaped report addresses enter the UUID lookup; other addresses use the alias index. Bulk ingestion casts known canonical ID arrays at the SQL boundary and keeps the existing indexed row-lock protocol. Group, receiver and other resource identifiers are unchanged.

## Application layers

```mermaid
flowchart TB
    Browser[Browser] --> App[Application listener :8080]
    API[API clients] --> App
    Jobs[Scheduled jobs and scripts] --> App

    subgraph Echo[Echo replica]
        App --> Router[Application ServeMux]
        Router --> Web[Browser routes]
        Router --> JSON[JSON API routes]
        Router --> Ping[Ping and execution routes]

        Web --> Auth[Principal authentication and authorization]
        JSON --> Auth
        Ping --> Credential[Signal credential validation]

        Auth --> Services[Resource operations]
        Credential --> Services

        Management[Management listener :8081] --> Probes[Health, readiness and optional metrics]

        subgraph Worker[Background components]
            Scheduler[Schedule monitoring]
            Delivery[Notification worker pool]
            Maintenance[Maintenance]
        end
    end

    Services --> DB[(PostgreSQL)]
    Probes -->|Database readiness and metrics| DB

    DB -.->|LISTEN / NOTIFY| Scheduler
    DB -.->|LISTEN / NOTIFY| Delivery
    DB -.->|Scheduler advisory lock| Scheduler
    DB -.->|Maintenance advisory lock| Maintenance
    Scheduler -->|State transitions| DB
    Delivery <-->|Queue and delivery results| DB
    Maintenance -->|Prune and vacuum| DB

    Delivery --> Webhook[Webhook destinations]
    Delivery --> SMTP[SMTP server]
    Monitor[Infrastructure monitoring] --> Management
```

The application listener uses a single `http.ServeMux` for browser, API and ping routes. Protected browser routes select a precomposed access policy (authenticated, administrator, group-scoped, global, or all groups) that always authenticates before authorization and scope resolution. JSON API routes compose their own bearer/session authentication with group read, group write, or instance authorization; they do not reuse browser access policies. Browser routes also refresh setup state and enforce same-origin writes. HTTP instrumentation reads the matched route pattern from the request rather than resolving the route a second time.

Ping routes use their own signal credential rather than a browser or API principal. The management listener is separate and has no application route prefix. The diagram shows one all-in-one replica. The scheduler is elected; dispatchers can run on multiple replicas and maintenance uses its own lock. The ports shown are defaults.

## Packages

| Package                                                    | Responsibility                                                   |
| ---------------------------------------------------------- | ---------------------------------------------------------------- |
| `internal/cli`, `internal/bootstrap`, `internal/app`       | Configuration, dependency construction and application lifecycle |
| `internal/http/auth`, `internal/http/middleware`           | Authentication principals and authorization                      |
| `internal/http/server`, `internal/http/endpoint`           | HTTP route registration and handlers                             |
| `internal/signal`, `internal/notification`                 | Scheduling, receiver configuration and delivery                  |
| `internal/group`, `internal/accounts`, `internal/apitoken` | Ownership, accounts and API credentials                          |
| `internal/secret`, `internal/security`                     | Credential references and cryptographic operations               |
| `internal/postgres`                                        | Persistence, scoped access, lifecycle transitions and migrations |
| `internal/maintenance`                                     | Housekeeping                                                     |
| `web`                                                      | Embedded application assets                                      |
| `templates`                                                | Notification template presets                                    |

## Resource mutations

Browser and REST mutations authorize the current principal and reject edits to YAML-managed resources. Declarative reconciliation instead resolves explicit ownership or adoption inside the same organization lock. Both paths then call the same transaction-scoped PostgreSQL persistence functions for groups, secrets, receivers and signals. These functions own immutable identifiers and slugs, credential encryption, receiver secret dependencies, signal schedule updates, assignment replacement and cancellation of inactive deliveries. Reconciliation also records ownership, encrypted fingerprints and optional resource revisions in its transaction.

Signal configuration is stored in `signals`, while high-frequency runtime timestamps, monitoring state, pause state and scheduler indexes live in `signal_state`. The configuration row remains the shared serialization point. Reports lock it before reading a fresh runtime snapshot, and configuration changes update derived schedule inputs transactionally. Signal updates lock the existing scoped configuration row before comparing schedule settings with persisted state. A new signal, changed schedule or explicit first arming recalculates the cron deadline; metadata-only edits retain it. Ordinary replacements apply the submitted mute choices and can explicitly arm a waiting signal. YAML updates and adoption preserve existing mutes for retained assignments and never arm existing signals. Ordinary secret rotation retains its source, while a declarative replacement may change the binding source and encrypts it against the same immutable identity.

## Lifecycle and delivery

Signals start Waiting or are armed immediately. The scheduler records a Missing transition when a schedule deadline plus grace period expires or an execution exceeds its runtime limit. Explicit failures also mark a signal Missing. Standalone successful pings restore an alerting signal; successful correlated executions must satisfy the recovery rules described in [Signals](../guides/signal.md#recovery-after-a-failed-execution). PostgreSQL stores execution outcomes and events and queues notifications for eligible Missing and Restored transitions. Repeated failures while Missing do not create duplicate Missing transitions.

### Standalone ping processing

A successful report without a correlation ID can use a shorter transaction path when its signal is unpaused, not alerting and has not exceeded its schedule deadline. After authenticating and locking the signal, PostgreSQL checks for any active execution or a latest implicit execution that expired. This check uses the active and implicit-latest execution indexes and reads committed execution state after acquiring the signal lock. If neither condition applies, the existing execution insert, schedule update and activity insert are sent as one ordered PostgreSQL batch inside the same transaction. Reports that require correlation, expiration, pause handling, recovery or notification generation use the complete lifecycle. Both paths retain the same history and commit before acknowledging success; no cache or new persistence layer is involved.

### Event-driven scheduling

```mermaid
flowchart TB
    A["Replica acquires worker advisory lock"] --> B["Listen for committed earlier deadlines"]
    B --> C["Process overdue schedule and runtime deadlines"]
    C --> D["Read earliest pending deadline from PostgreSQL"]
    D --> E{"Pending deadline?"}
    E -->|Yes| F["Wait for timer, notification or cancellation"]
    E -->|No| G["Wait for notification or cancellation"]
    F -->|"Timer or notification"| C
    G -->|Notification| C
    F -->|Cancellation| H["Stop worker session"]
    G -->|Cancellation| H
```

Schedule deadlines are considered for signals not already alerting; runtime deadlines are considered for every unfinished run with a limit. A periodic fallback check runs every 30 seconds even when no deadline is pending. PostgreSQL maintains a generated schedule deadline in `signal_state` using the runtime timestamps and two derived schedule inputs (interval and grace period). The exact generated deadline is not indexed. A partial runtime index covers `next_check_at`, a conservative persisted check time present only for eligible unpaused, non-alerting signals. Ordinary reports preserve an earlier check as their exact deadline advances; a trigger initializes or clamps it when eligibility or the deadline changes, and a database constraint enforces that a check cannot be later than the exact deadline. Overdue selection uses separate indexed branches for schedule, hard execution, warning and timed-pause deadlines, deduplicates signal IDs and locks them in ID order. The scheduler takes the earliest eligible check or deadline from each branch. The lag metric evaluates exact schedule deadlines for potentially overdue indexed checks, not the age of an early check. After processing the exact deadlines under the configuration row locks, the scheduler advances consumed early checks in one bounded update. Signal and execution triggers notify the scheduler when a row introduces an eligible check or deadline or moves its earliest check or deadline earlier. Postponed, unchanged and removed deadlines do not notify: the existing timer can fire early and reread durable state safely. Resumption always notifies because it can expose suspended execution deadlines. Execution triggers compare running deadlines without querying the parent signal, so an earlier deadline on a paused run may conservatively notify. The leader subscribes before reading deadlines and coalesces committed notifications. A worker callback that returns also wakes the leadership listener, allowing it to release the advisory lock without waiting for another notification. A storage error triggers a short backoff before another cycle. Pings and deadline processing use the same signal row lock, so an overdue completion cannot overwrite an already expired execution. Each scheduler transaction locks at most 100 distinct signals. Candidate searches take bounded batches from each deadline type and deduplicate them before locking in ID order. A signal may have multiple due executions, which are processed together under its lock. After each commit the scheduler reads the next deadline; if work is still overdue its timer fires immediately, without relying on another notification.

Each dispatcher wakes on PostgreSQL notifications or deadlines, with a 30-second fallback check. The configurable delivery pool fans out notifications to independent loops; persistent leases serialize unfinished events per signal/receiver pair. The signal worker orchestrates claim, send and acknowledgement. PostgreSQL owns the claim transaction, credential resolution and token-fenced completion. Network sends run outside database transactions. Failed notifications are recorded and retried according to the configured budget; storage errors trigger worker error backoff. Expired leases are recoverable by any dispatcher.

### Notification delivery and retries

```mermaid
flowchart TB
    A["Missing or Restored transition"] --> B{"Receiver assigned, enabled and opted into event?"}
    B -->|No| C["Keep event history without delivery"]
    B -->|Yes| D["Commit event and queue entry together"]
    D --> E["Wake delivery workers"]
    E --> F["Claim earliest eligible event for signal/receiver pair"]
    F --> G["Decrypt settings and resolve scoped secrets"]
    G --> H["Commit lease"]
    H --> I["Render and send outside transaction, or retain preparation error"]
    I --> J{"Lease still current at acknowledgement?"}
    J -->|No| K["Discard stale result"]
    J -->|Yes| L["Commit outcome and remove or reschedule queue entry"]
    H -->|Worker interrupted| M["Wait for lease expiry"]
    M --> F
    L -->|Retry due| F
```

The event and its queued notifications are committed together. The claim and acknowledgement use separate short transactions. Workers process events in order for each signal/receiver pair while unrelated pairs can proceed concurrently. An interrupted send or failed acknowledgement can repeat a notification after its lease expires. The stable delivery ID lets webhook consumers deduplicate attempts. See [Operations](../administration/operations.md#delivery-policy) for the retry policy and [History and availability](../guides/history.md) for attempt history.

## Web UI

The shared layout lives in `web/templates/layouts/`, reusable partials in `web/templates/components/`, and individual pages in `web/templates/pages/`. Each page defines `content` and optionally `head`. The server clones the shared template set for every page at startup and executes the selected set directly. Page-specific view models embed the shared layout and expose only the resource data required by their template. Frontend logic lives in `web/src/` as strict TypeScript modules. The base layout loads one generated `web/static/js/app.js` bundle; page-specific modules initialize only when their matching controls are present. Go templates and `data-*` attributes define the interface between rendering and frontend behavior. Resource configuration uses native dialogs with shared open-on-load, return navigation, backdrop dismissal and unsaved-change handling. Signal monitoring pages remain separate from the reusable signal editor. Compact dialogs are used for small forms and confirmations, standard dialogs for signals and wide dialogs for receivers. `web/static/css/echo.css` contains the application styles; `/theme.css` supplies the active Themekit palette.

## Access boundaries

Personal tokens inherit current account permissions. Group and instance tokens are independent principals. The repository checks resource scope in addition to HTTP authorization. Secrets are resolved in supported receiver connection fields and template variables at delivery time, using the receiver's own scope.

Receiver muting is stored on the signal-to-receiver assignment. The repository serializes changes with signal reports and deadline processing, cancels queued deliveries for inactive assignments, and prevents manual retries while muted. Receiver definitions and assignments on other signals are unaffected.
