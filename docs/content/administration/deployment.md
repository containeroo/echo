# Deployment

Echo requires PostgreSQL. The application (8080), ingestion (8082) and optional status (8083) listeners share the optional route prefix. Management (8081) always serves unprefixed routes.

## Runtime roles

The default roles are `server`, `ingestion`, `scheduler`, `dispatcher` and `maintenance`. Set `--roles` or `ECHO__ROLES` to select the complete list of roles for a process. The optional [status role](#public-status-and-badges) must be selected explicitly.

```sh copy=false
./echo --roles=server
./echo --roles=ingestion
./echo --roles=scheduler,maintenance
./echo --roles=dispatcher
```

Use the same Echo version and database for all components. All processes except standalone status readers need the same receiver encryption key. Server processes expose browser and API routes; ingestion processes expose ping and execution-report routes. Route both `/ping` and `/ping/` beneath any configured application prefix to ingestion, and route the remaining application paths to server. A process with both roles listens on separate ports. Every process exposes its management listener; worker-only processes do not start an application listener. Readiness checks PostgreSQL and, for dispatcher roles, an active notification subscription. A scheduler standby is ready without holding leadership.

Exactly one scheduler holds the scheduler advisory lock; additional scheduler replicas provide failover. Dispatcher replicas independently claim durable notification work, so their configured delivery-worker counts add together. Delivery remains at least once. Maintenance instances coordinate through their separate database lock. Each dispatcher and scheduler uses a dedicated PostgreSQL listener connection in addition to its connection pool; maintenance uses a dedicated connection while running. Size database connection budgets for all replicas and pools as well as these extra connections.

Every process applies migrations under the existing migration lock at startup. A migration lock does not make mixed application versions compatible: follow the upgrade notes and stop old replicas when required. Declarative configuration is applied and reloaded by server-role processes only; give all such processes the same configuration and template catalogs. An ingestion-only or worker-only process does not apply a configured resource directory. All roles must use consistent database, retention, notification, and encryption settings where relevant.

The [combined example](https://github.com/containeroo/echo/tree/main/deploy/kubernetes/combined) runs all roles in each replica. The [distributed example](https://github.com/containeroo/echo/tree/main/deploy/kubernetes/distributed) provides separate Deployments and application Services. Create the `echo` namespace and shared Secret first, set the same public URL on all Deployments, pin an image version, then apply the example with `kubectl apply -k deploy/kubernetes/distributed`. It is an alternative to the all-in-one Deployment; remove or scale down that Deployment when switching to distributed roles. The distributed example starts two replicas of each role: both server, ingestion, and dispatcher replicas can work concurrently; one scheduler is active and the other stands by, while maintenance replicas coordinate through a database lock. These are availability examples, not a throughput guarantee. The separately supplied `httproute-example.yaml` is not included in the kustomization: edit its Gateway parent, hostname and route prefix before applying it.

Worker-only Deployments need no application Service; configure your Prometheus discovery to scrape the management port on selected pods. Configure network policy to permit PostgreSQL access from every role and outbound receiver connections from dispatchers. Adjust resource requests, termination grace periods, disruption budgets and scaling policies for each workload. The example's `ECHO__DATABASE_MAX_CONNS=4` is a per-process pool limit, not a cluster-wide limit; include dedicated scheduler and dispatcher listener connections when sizing PostgreSQL. Increasing replicas cannot increase PostgreSQL capacity. If using an HPA, bound its replica count to fit the database connection budget and use observed queue delay and saturation alongside CPU.

## Public status and badges

A new installation serves no public status routes. Enable the `status` role and set `ECHO__STATUS_PUBLIC_URL` on the **server** to show the Sharing tab to group managers. The URL alone never starts a listener. Use a separate hostname for the status listener because its paths overlap with the authenticated application. Route only that hostname to port 8083. The shared route prefix applies to generated links and public routes.

### Combined process

Keep the existing database and receiver key settings and explicitly select all six roles.

```sh
ECHO__ROLES=server,ingestion,scheduler,dispatcher,maintenance,status
ECHO__STATUS_PUBLIC_URL=https://status.example.com
```

### Standalone reader

Start the regular server first so it can apply the schema migration. Set `ECHO__STATUS_PUBLIC_URL=https://status.example.com` on that server. Deploy the same image separately with `ECHO__ROLES=status` and its own `ECHO__DATABASE_URL`. Leave the receiver encryption key and application credentials out of the status deployment. This role skips migrations and opens read-only transactions. Its readiness check verifies that both publication views are accessible.

For database-level isolation, provision a dedicated PostgreSQL login without inherited application grants. Assuming the default schema and an existing login named `echo_status`, grant only the following schema and view permissions in the Echo database.

```sql
GRANT USAGE ON SCHEMA public TO echo_status;
GRANT SELECT ON public.published_status, public.published_availability TO echo_status;
```

Keep management on the internal network. The anonymous listener has a separate limit of 100 requests per second and 16 concurrent requests per process. Echo omits access logs on this listener. Configure proxies to redact unlisted links as well.

### Publish a signal

Open a signal as a group manager and select **Sharing**. Enter an explicit public label and save the visibility. Echo never uses the internal signal name as a fallback.

| Visibility        | Signal page and SVG badges | Public group page |
| ----------------- | -------------------------- | ----------------- |
| Private (default) | Disabled                   | Hidden            |
| Unlisted          | Anyone with the link       | Hidden            |
| Public            | Anyone with the link       | Listed            |

Use the preview to copy a badge URL, Markdown or HTML. The signal page and both badges share a random, revocable key. The group page has its own key and returns 404 when no public signals remain.

| Route                            | Content                                                                                                           |
| -------------------------------- | ----------------------------------------------------------------------------------------------------------------- |
| `/signals/{key}`                 | Public label, current state and availability                                                                      |
| `/badges/{key}/status.svg`       | Active, missing, waiting or paused                                                                                |
| `/badges/{key}/availability.svg` | Percentage of recorded monitoring time available over the last 30 days, excluding pauses, or N/A without coverage |
| `/groups/{group-key}`            | Public labels, states and links to listed signals                                                                 |

Treat unlisted links as secrets. Anyone who receives one can share it. **Replace signal links** rotates the signal key. Switching from public to unlisted rotates it automatically. Making a signal private, moving it to another group or deleting it revokes the publication. Successful responses allow 15 seconds of caching. Third-party image proxies may keep copies longer.

## Ingestion tuning

Durable ping microbatching is enabled by default. The [configuration reference](configuration.md#durable-ping-microbatching) defines the limits; the examples explicitly use the same balanced defaults.

| Setting                       | Compose and combined Kubernetes | Distributed role   |
| ----------------------------- | ------------------------------- | ------------------ |
| `ECHO__INGESTION_BATCH_SIZE`  | `64`                            | `64` (ingestion)   |
| `ECHO__INGESTION_BATCH_DELAY` | `2ms`                           | `2ms` (ingestion)  |
| `ECHO__INGESTION_WORKERS`     | `2`                             | `2` (ingestion)    |
| `ECHO__INGESTION_QUEUE_SIZE`  | `4096`                          | `4096` (ingestion) |
| `ECHO__SCHEDULER_BATCH_SIZE`  | `256`                           | `256` (scheduler)  |

These are per-process settings, not cluster-wide limits. The Kubernetes examples allow up to one CPU and 512 MiB of memory per ingestion-capable process, with requests of 250m CPU and 256 MiB of memory. The other distributed roles retain their smaller example budgets. Scale resources to observed demand; in particular, the optional CPU-based HPA uses CPU requests as its utilization denominator.

For dedicated high-throughput ingestion, consider the measured `128` / `5ms` / `2` workers profile. One worker with the same size and delay may improve CPU efficiency at the cost of peak throughput. Keep the balanced defaults until your own measurements justify an override; low-traffic latency and sustained retention were not exercised in the peak-throughput comparison. Monitor queue wait, fallback frequency, request latency and database pool saturation before increasing worker counts or replicas. The four-connection distributed example pool is a starting point, not the 12-connection-per-process budget used in the high-throughput benchmark. See [Performance](../reference/performance.md) for benchmark charts, measured CPU efficiency and the reasoning behind each default, and [Development](../reference/development.md#example-results) for example benchmark commands.

For large outages, a scheduler batch size of `1024` reduced observed completion time further in local tests, but larger transactions may hold more signal locks for longer. Start with `256` and monitor scheduler lag, transaction duration and recovery latency. Set the same value on every scheduler replica. The number of active schedulers remains one.

The Compose example accepts overrides for all five settings through the environment or its `.env` file. Set `ECHO__INGESTION_BATCH_SIZE=0` to disable batching. When running the local Go process with `make run` or `make serve`, the application defaults apply; set environment variables on that process (or pass flags through `RUN_ARGS`) to override them. The Compose service environment is not inherited by the host binary.

## PostgreSQL tuning

Echo works with PostgreSQL's default settings and does not modify the database server configuration. For high-throughput deployments, consider the following starting point in `postgresql.conf` or the equivalent settings provided by your database operator or managed service:

```ini
wal_compression = lz4
max_wal_size = 4GB
```

WAL compression reduces the size of full-page images and requires a PostgreSQL build with LZ4 support. Increasing `max_wal_size` reduces WAL-triggered checkpoint frequency, which can reduce repeated full-page writes. It is a soft limit, not a disk usage quota; allow sufficient disk space and consider the potential impact on crash recovery time. Keep `fsync`, `full_page_writes` and `synchronous_commit` enabled.

For Docker Compose, add the following `command` to the existing `echo-db` service if tuning is needed:

```yaml
services:
  echo-db:
    command: ["postgres", "-c", "wal_compression=lz4", "-c", "max_wal_size=4GB"]
```

In a local PostgreSQL 19 benchmark with one million healthy interval signals, 32 concurrent requests and a three-minute measurement window, combining these settings reduced measured WAL generation from approximately 28.8 KB to 2.75 KB per successful ping (90.5%), while throughput increased from approximately 7,916 to 8,300 pings per second. These results are workload-specific and are not a production capacity guarantee.

A separate 60-second benchmark with 100,000 signals and four ingestion processes measured approximately 952 bytes of WAL per ping with a 4 GB WAL budget and compression disabled, versus 651 bytes with a 16 GB budget and LZ4 compression. Neither 16 GB run completed a checkpoint during measurement, so this is not evidence of the same savings over sustained operation. Consider 16 GB only for high-volume installations with sufficient disk space and acceptable recovery requirements.

Small deployments generally do not need this tuning. For larger deployments, monitor WAL generation, checkpoint frequency, disk usage and request latency before adjusting settings. See [Development](../reference/development.md) for the benchmark tooling and PostgreSQL tuning options.

## Docker

Use the published `ghcr.io/containeroo/echo` image with an existing PostgreSQL database. See [Getting started](../getting-started.md) for the `docker run` command. Images are published for Linux amd64 and arm64; a release must exist before its image can be pulled. Pin a published release tag for production.

## Docker Compose

The [Docker Compose example](https://github.com/containeroo/echo/blob/main/deploy/docker-compose.yaml) runs the published Echo image and PostgreSQL 19 with a persistent named volume. The application port is bound to loopback by default, and PostgreSQL is published only on loopback (`127.0.0.1:5432` by default). The management listener remains internal to the Compose network. The same file is used by `make run` for local development.

Download the example into a deployment directory (or use the file from your checkout):

```sh
mkdir -p echo
cd echo
curl -fsSLO https://raw.githubusercontent.com/containeroo/echo/main/deploy/docker-compose.yaml
```

Create the `.env` file once, before the first start. This command refuses to overwrite an existing file:

```sh
(
  umask 077
  set -C
  cat > .env <<EOF
POSTGRES_PASSWORD=$(openssl rand -hex 32)
ECHO__SETUP_TOKEN=$(openssl rand -hex 32)
ECHO__RECEIVER_ENCRYPTION_KEY=$(openssl rand -base64 24)
ECHO__PUBLIC_URL=http://localhost:8080
ECHO__INGESTION_PUBLIC_URL=http://localhost:8082
ECHO_IMAGE_TAG=latest
EOF
)
```

Use a URL-safe database password (the generated hexadecimal password is suitable), because it is interpolated into the database connection URL. Save and back up `.env` securely; do not commit it. Reuse the same database password and encryption key on subsequent starts. Set `ECHO_IMAGE_TAG` to an available release tag for production.

```sh
docker compose -f docker-compose.yaml up -d
```

Open `http://localhost:8080/setup` and use the setup token in `.env` to create the first administrator. Follow [Getting started](../getting-started.md#create-the-first-signal) to configure your first signal.

For production, set `ECHO__PUBLIC_URL` to your external HTTPS address. Remove the local `ECHO__INGESTION_PUBLIC_URL` override when your reverse proxy routes `/ping` on the same host. Set it explicitly for a dedicated ingestion address. The example uses an internal, unencrypted PostgreSQL connection on the private Compose network; configure database TLS if your environment requires it. Set `ECHO_BIND_ADDRESS` and `ECHO_PORT` in `.env` only if you need to change the host binding, and keep the public URL consistent. Set `ECHO_POSTGRES_PORT` to change the host database port if needed; its binding remains loopback-only. Do not expose the database or management listener publicly.

To upgrade, back up PostgreSQL and the encryption key, change `ECHO_IMAGE_TAG`, then run:

```sh
docker compose -f docker-compose.yaml pull echo
docker compose -f docker-compose.yaml up -d
```

`docker compose -f docker-compose.yaml down` stops the stack without deleting the database volume. Do not use `down -v` unless you intend to delete all stored data.

## Kubernetes

The repository includes [combined](https://github.com/containeroo/echo/tree/main/deploy/kubernetes/combined) and [distributed](https://github.com/containeroo/echo/tree/main/deploy/kubernetes/distributed) examples, plus a shared Secret template and optional PrometheusRule in the parent directory. Adapt them to your namespace, database, ingress and network policy. The examples do not provision PostgreSQL or ingress. The Secret and PrometheusRule are not included in either kustomization; configure and apply them separately.

Provide these values in a Kubernetes Secret named `echo` (replace all example values):

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: echo
  namespace: echo
type: Opaque
stringData:
  ECHO__DATABASE_URL: postgres://echo:CHANGE_ME@postgres/echo
  ECHO__RECEIVER_ENCRYPTION_KEY: CHANGE_ME
  ECHO__SETUP_TOKEN: CHANGE_ME
```

After creating the namespace and Secret, apply the combined example with `kubectl apply -k deploy/kubernetes/combined`. Apply the distributed example instead with `kubectl apply -k deploy/kubernetes/distributed`; do not run both layouts against the same deployment without planning the transition.

Generate the receiver encryption key once with `openssl rand -base64 24` (exactly 32 ASCII bytes) and the setup token separately with `openssl rand -hex 32` (64 hexadecimal characters; minimum 32 bytes until setup is complete). Store the generated 32-character encryption key literally and reuse it across restarts and replicas. See [Receiver encryption key](configuration.md#receiver-encryption-key) for the required format and backup considerations. Do not commit real credentials. Configure database TLS as required by your PostgreSQL deployment.

The sample Deployment uses three replicas, ports 8080, 8081 and 8082, and management probes on `/healthz` and `/readyz`. The Service exposes ports 8080 and 8082. For a shared hostname, route the `/ping` path prefix to 8082 and other requests to 8080. For a dedicated hostname, set `ECHO__INGESTION_PUBLIC_URL` to that origin (for example, `https://ping.example.com`) and forward it to 8082. Configure an internal monitoring Service or equivalent scrape discovery for port 8081 if required. Do not route the management listener publicly.

## Multiple replicas

Point every replica at the same PostgreSQL database and schema, with matching public URL and authentication settings (including the OIDC session secret). All replicas serve the dashboard and accept pings. One scheduler owns the PostgreSQL session advisory lock; every dispatcher replica can process notification deliveries. Use a direct or session-pooled database connection for this deployment.

The elected scheduler subscribes to PostgreSQL notifications before reading persisted deadlines. A committed change that introduces or advances a deadline wakes the schedule worker; ordinary pings that only postpone deadlines do not. Resuming a paused signal also wakes the scheduler. Enqueuing, removing or rescheduling a notification wakes every delivery worker. Delivery workers also check the queue every 30 seconds as a fallback. Configure `--delivery-workers` and the database pool size as described in [Operations](operations.md#delivery-concurrency-and-diagnostics). Standbys retry election every 3–5 seconds. After a scheduler disconnects, its successor reads pending deadlines. Dispatchers independently reclaim abandoned deliveries when their persisted leases expire. Each webhook attempt for the same event and receiver carries the same `Idempotency-Key`.

## Backups and upgrades

Back up PostgreSQL and the original receiver encryption key before upgrading. See [Upgrading](upgrading.md) for migration boundaries, Compose volume compatibility and notification template changes.
