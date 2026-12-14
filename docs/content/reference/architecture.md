# Architecture

Echo monitors signals, records their history, and sends notifications when their state changes. PostgreSQL is the shared, durable store for the application and its background workers.

## Overview

```mermaid
flowchart TB
    People[Browser and API clients] --> WebHTTP[Browser and API HTTP routes]
    Jobs[Jobs and services] --> PingHTTP[Ping and execution HTTP routes]
    WebHTTP --> Server[Server role]
    PingHTTP --> Ingestion[Ingestion role]
    Server <--> DB[(PostgreSQL)]
    Ingestion <--> DB
    DB <--> Scheduler[Scheduler]
    DB <--> Dispatcher[Notification dispatcher]
    DB <--> Maintenance[Maintenance worker]
    Dispatcher --> Receivers[Webhook and email receivers]
```

HTTP routes receive requests and pass them to the corresponding Echo role. The server role provides the browser and API; the ingestion role handles ping and execution reports. In a combined process, both route sets share a listener. In a split deployment, ingestion processes serve their own ping routes. All roles share the same database.

## Ingestion

```mermaid
flowchart TB
    Report[Ping or execution report] --> Validate[Resolve signal and check its credentials]
    Validate --> Update[Update monitoring state and history]
    Update --> Transition{State changed?}
    Transition -->|Yes| Event[Record event and queue eligible notifications]
    Transition -->|No| Commit[Commit transaction]
    Event --> Commit
    Commit --> Response[Return success]
```

A successful response is returned after PostgreSQL commits. Ordinary pings are collected into bounded batches by default; reports that need additional lifecycle handling use the individual path. A client that disconnects after admission may not know whether its report committed.

See [Signals](../guides/signal.md) and [ingestion configuration](../administration/configuration.md#durable-ping-microbatching).

## Scheduler

```mermaid
flowchart TB
    Start[Scheduler elected] --> Deadlines[Read next deadline]
    Deadlines --> Wait[Wait for deadline or notification]
    Wait --> Check[Check due signals and executions]
    Check --> Change{State changed?}
    Change -->|Yes| Record[Record event and queue eligible notifications]
    Change -->|No| Deadlines
    Record --> Deadlines
```

One scheduler is elected across replicas. It checks for missed signal schedules, execution deadlines, and timed pause expiry. A periodic check also recovers from missed notifications.

A single active scheduler keeps deadline selection and wake-ups coordinated while still allowing standby replicas to take over if the leader stops. Multiple active schedulers are possible in principle, but would require a different coordination design and testing for duplicate transitions, contention, and fair progress. Add that complexity if measured scheduler lag shows one scheduler cannot keep up.

See [Signals](../guides/signal.md) for state and deadline behavior.

## Notification dispatcher

```mermaid
flowchart TB
    Queue[Pending notification] --> Claim[Claim delivery and commit lease]
    Claim --> Send[Send to receiver]
    Send --> Result{Delivery result}
    Result -->|Success| Done[Record success]
    Result -->|Failure| Budget{Retries remaining?}
    Budget -->|Yes| Retry[Record failure and schedule retry]
    Budget -->|No| Exhausted[Record exhausted delivery]
    Retry --> Queue
```

Dispatchers send outside the database transaction. They preserve ordering for each signal and receiver, and allow at most one active attempt per receiver across replicas. An interrupted attempt can be repeated after its lease expires, so webhook receivers can use the stable delivery ID to deduplicate.

See [Delivery policy](../administration/operations.md#delivery-policy) and [notification history](../guides/history.md).

## Maintenance worker

```mermaid
flowchart TB
    Schedule[Scheduled or requested maintenance] --> Select[Find history and sessions to clean up]
    Select --> Remove[Delete eligible records in bounded batches]
    Remove --> More{More work?}
    More -->|Yes| Select
    More -->|No| Wait[Wait for the next run]
    Wait --> Schedule
```

Maintenance processes coordinate through a database lock. By default, Echo targets the newest 1,000 ordinary ping events per signal through eventual cleanup; time-based retention also applies. The count limit is configurable and can be disabled; important transitions and active work follow their own retention rules.

See [Maintenance](../administration/maintenance.md) for retention settings and cleanup behavior.

## PostgreSQL

```mermaid
flowchart TB
    Echo[Echo application and workers] <--> DB[(PostgreSQL)]
    DB --- Configuration[Accounts, signals, receivers and configuration]
    DB --- State[Current monitoring and execution state]
    DB --- History[Events and history]
    DB --- Deliveries[Notification queue and delivery results]
```

PostgreSQL is the source of truth shared by every replica. It stores current state, history, configuration, and queued work; its transactions keep related changes together. Workers also use database coordination and notifications to share work and wake when needed.

See [Operations](../administration/operations.md) and [Monitoring and metrics](../administration/monitoring.md).

## Deployment

```mermaid
flowchart TB
    subgraph Combined[Combined deployment - default]
        All[Echo process: application and all workers]
    end
    subgraph Split[Split deployment - optional]
        Server[Server: browser and API]
        Ingestion[Ingestion: ping and execution endpoints]
        Workers[Scheduler, dispatcher and maintenance roles]
    end
    All <--> Database[(Shared PostgreSQL)]
    Server <--> Database
    Ingestion <--> Database
    Workers <--> Database
```

By default, each Echo process runs all roles. A deployment can instead run roles separately and scale ingestion or dispatcher processes independently. Both layouts use PostgreSQL as shared storage; splitting roles does not by itself increase database capacity. Replicas sharing a database must use consistent configuration and the same receiver encryption key.

### Role concurrency

| Role        | Concurrency                                                                                                                                                                                                                               |
| ----------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Server      | Multiple replicas can handle requests; there is no fixed application worker count.                                                                                                                                                        |
| Ingestion   | Multiple replicas can accept reports. Batching uses 2 workers per process by default, configurable from 1 to 32; batches collect up to 64 ordinary pings with a 2ms maximum collection delay. Set batch size to zero to disable batching. |
| Scheduler   | One active scheduler per shared database, processing up to 256 distinct signals per transaction by default; other scheduler processes stand by for failover.                                                                              |
| Dispatcher  | Multiple replicas can deliver notifications. Each has 4 workers by default, configurable from 1 to 32; at most one attempt per receiver is active across replicas.                                                                        |
| Maintenance | Multiple processes can run the role, but only one holds the maintenance lock and performs a pass at a time.                                                                                                                               |

These counts apply per Echo process unless stated otherwise. Replicas also share PostgreSQL capacity, and each process needs its own connection budget.

See [Deployment](../administration/deployment.md) for routing, replica coordination, and examples.
