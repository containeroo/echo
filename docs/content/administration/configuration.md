# Configuration

Echo uses command-line flags and environment variables. Flags use kebab-case; the corresponding environment variables use the `ECHO__` prefix and uppercase underscore-separated names. Use `./echo --help` (or `go run ./cmd/echo --help`) for the complete reference of the installed version.

## Server and database

Incoming ping traffic can be bounded per Echo instance with `--ping-rate-limit` (`ECHO__PING_RATE_LIMIT`, requests per second) and `--ping-concurrency` (`ECHO__PING_CONCURRENCY`, in-flight requests). Both default to `0`, which disables the corresponding limit. The rate limiter permits a burst of one second's configured rate. Excess requests receive HTTP 429 for the rate limit or HTTP 503 for exhausted concurrency, with `Retry-After: 1`. These limits are local to each replica, so aggregate capacity changes with the number of replicas. Clients should retry with backoff.

Use `--signal-rate-limit` (`ECHO__SIGNAL_RATE_LIMIT`) and `--group-rate-limit` (`ECHO__GROUP_RATE_LIMIT`) for shared per-second report budgets across replicas. Both default to zero (off) and accept up to 1,000,000. Use the same values on every ingestion replica. UUIDs and aliases share an allowance. Successful pings, failures and execution actions consume slots after authentication. Rejected transactions roll back their charges. Exhaustion returns HTTP 429 with `Retry-After: 1`.

Each budget resets on the first report at least one second after its window started. Enabling either shared limit switches ordinary pings to individual database transactions and adds counter writes. A busy group can contend on its shared counter. Keep the instance limits for protection before database access and benchmark with your chosen settings.

### Group quotas

Set `--max-signals-per-group`, `--max-receivers-per-group` and `--max-secrets-per-group` (or `ECHO__MAX_SIGNALS_PER_GROUP`, `ECHO__MAX_RECEIVERS_PER_GROUP` and `ECHO__MAX_SECRETS_PER_GROUP`) to limit each resource independently. Values range from 0 (default, disabled) to 1,000,000. Apply identical settings on every replica. These limits apply to new group resources including configuration reconciliation and transfers into a full group. Global receivers and secrets are exempt. Lowering a quota preserves existing resources and allows edits and deletions. The UI and API report HTTP 409 when a group is full.

### Listeners and URLs

| Flag                          | Environment variable              | Purpose                                                                              |
| ----------------------------- | --------------------------------- | ------------------------------------------------------------------------------------ |
| `--listen-address`            | `ECHO__LISTEN_ADDRESS`            | Application listener, default `127.0.0.1:8080`                                       |
| `--management-listen-address` | `ECHO__MANAGEMENT_LISTEN_ADDRESS` | Operational listener, default `127.0.0.1:8081`                                       |
| `--roles`                     | `ECHO__ROLES`                     | Comma-separated [runtime roles](deployment.md#runtime-roles). Status is opt-in       |
| `--status-listen-address`     | `ECHO__STATUS_LISTEN_ADDRESS`     | Status listener, default `127.0.0.1:8083` (`:8083` in the container)                 |
| `--status-public-url`         | `ECHO__STATUS_PUBLIC_URL`         | External status URL. Set on the server to enable the Sharing tab                     |
| `--status-rate-limit`         | `ECHO__STATUS_RATE_LIMIT`         | Status requests per second per instance, default `100`. Zero disables the rate limit |
| `--ingestion-listen-address`  | `ECHO__INGESTION_LISTEN_ADDRESS`  | Reporting listener, default `127.0.0.1:8082`                                         |
| `--ingestion-public-url`      | `ECHO__INGESTION_PUBLIC_URL`      | Base URL for generated ping links, defaults to `--public-url`                        |
| `--public-url`                | `ECHO__PUBLIC_URL`                | Browser-visible URL, default `http://127.0.0.1:8080`                                 |
| `--metrics`                   | `ECHO__METRICS`                   | Optional Prometheus instrumentation (disabled by default)                            |
| `--system-dashboard`          | `ECHO__SYSTEM_DASHBOARD`          | Enable administrator-only manual inspection (default false; requires metrics)        |
| `--system-targets`            | `ECHO__SYSTEM_TARGETS`            | Comma-separated management host:port addresses (default local only)                  |
| `--route-prefix`              | `ECHO__ROUTE_PREFIX`              | Shared application, status and ingestion path prefix                                 |
| `--database-url`              | `ECHO__DATABASE_URL`              | PostgreSQL connection URL                                                            |
| `--database-max-conns`        | `ECHO__DATABASE_MAX_CONNS`        | Maximum connections; zero selects driver defaults                                    |
| `--database-min-idle-conns`   | `ECHO__DATABASE_MIN_IDLE_CONNS`   | Minimum idle connections                                                             |
| `--setup-token`               | `ECHO__SETUP_TOKEN`               | Initial administrator setup token, at least 32 bytes until setup is complete         |
| `--receiver-encryption-key`   | `ECHO__RECEIVER_ENCRYPTION_KEY`   | Exactly 32 literal bytes. Optional for a standalone status process                   |

Use HTTPS for production public URLs. Mount the application listener behind your reverse proxy, and restrict the management listener to internal monitoring. Keep the database URL and encryption key in a secret store.

Set pool limits with the database flags, or use pgx connection URL parameters when the flags are zero. Keep enough connections available for concurrent HTTP operations and background work.

## Scheduler

`--scheduler-batch-size` (`ECHO__SCHEDULER_BATCH_SIZE`, default `256`, range 1–1024) bounds the number of distinct signals processed in a single scheduler transaction. Keep the default unless measurements justify a different value. Larger batches can reduce transaction overhead but hold more signal locks at once, including while processing execution and pause deadlines. Use the same setting on scheduler replicas; only the elected scheduler processes deadlines. This setting does not change ping ingestion batch size or notification delivery concurrency.

## Setup token

`--setup-token` (`ECHO__SETUP_TOKEN`) authorizes creation of the first administrator. It must contain at least 32 bytes until the initial administrator exists. There is no explicit maximum length in the setup-token validator. Use a randomly generated ASCII token rather than a human-chosen password.

```sh
openssl rand -hex 32
```

This generates 32 random bytes encoded as 64 hexadecimal characters (64 ASCII bytes). Use the output literally, without the trailing newline. Once setup is complete, the setup endpoint is disabled and the token is no longer required by Echo. See [Authentication](authentication.md#first-administrator-and-local-recovery).

## Receiver encryption key

Echo encrypts stored receiver settings and reusable secrets with AES-256-GCM. This authenticated encryption protects sensitive data such as webhook URLs and headers, SMTP credentials and signing keys, and detects unauthorized changes to encrypted values. AES-256 requires a key of exactly 256 bits (32 bytes). Except for a standalone status process, Echo requires `ECHO__RECEIVER_ENCRYPTION_KEY` (or `--receiver-encryption-key`) to contain exactly 32 literal bytes.

### Generate a key

Generate the key once, before initializing a new database:

```sh
openssl rand -base64 24
```

OpenSSL generates 24 cryptographically random bytes and represents them as 32 ASCII characters without Base64 padding. Echo uses those 32 characters directly as the key; it does not Base64-decode them. The generated key has 192 bits of randomness, although the AES key itself is 256 bits long. ASCII avoids ambiguity between character count and byte count.

For a shell-based deployment, assign the result directly (command substitution removes the trailing newline):

```sh
export ECHO__RECEIVER_ENCRYPTION_KEY="$(openssl rand -base64 24)"
```

For Docker Compose, put the generated value in your protected `.env` file. For Kubernetes, store it in a Secret and inject it into the container as `ECHO__RECEIVER_ENCRYPTION_KEY`. Do not commit or log the value. Prefer environment variables or a secret store over passing the key on the command line.

To check the length of an existing environment variable without displaying its contents:

```sh
printf '%s' "$ECHO__RECEIVER_ENCRYPTION_KEY" | wc -c
```

The result must be `32`. Do not use `openssl rand -base64 32` (44 characters) or `openssl rand -hex 32` (64 characters) for this setting. Do not use a human-chosen password, truncate a longer key, or include whitespace or a trailing newline in the stored value.

### Keep and back up the key

Generate a separate key for each new installation, not each process start. Every replica connected to the same database must use the original key. Store it securely and back it up alongside your PostgreSQL backups. The database contains a cryptographic verifier that lets Echo reject a mismatched key during startup; it does not contain the original key.

Do not regenerate the key when restarting, upgrading or restoring Echo. Losing it prevents decryption of existing receiver settings and secrets. Echo does not currently provide automatic key rotation or re-encryption. For databases created with the previous Base64-decoded key format, see [Upgrading](upgrading.md#receiver-encryption-key-format). The receiver encryption key is independent of the setup token and OIDC session secret; generate those separately.

## Authentication

| Flag                        | Environment variable            | Default                                          |
| --------------------------- | ------------------------------- | ------------------------------------------------ |
| `--auth-mode`               | `ECHO__AUTH_MODE`               | `local`                                          |
| `--local-login`             | `ECHO__LOCAL_LOGIN`             | Disabled (local mode itself permits local login) |
| `--allow-user-registration` | `ECHO__ALLOW_USER_REGISTRATION` | Disabled                                         |
| `--session-lifetime`        | `ECHO__SESSION_LIFETIME`        | `720h` (30 days)                                 |
| `--allowed-groups`          | `ECHO__ALLOWED_GROUPS`          | Empty                                            |

Echo rejects unauthenticated mode. The optional external group allowlist is a sign-in gate; it does not grant Echo group membership.

### OIDC and trusted proxy

| Flag                         | Environment variable             | Purpose                                                                      |
| ---------------------------- | -------------------------------- | ---------------------------------------------------------------------------- |
| `--oidc-issuer`              | `ECHO__OIDC_ISSUER`              | OpenID Connect issuer URL                                                    |
| `--oidc-client-id`           | `ECHO__OIDC_CLIENT_ID`           | Registered client identifier                                                 |
| `--oidc-client-secret`       | `ECHO__OIDC_CLIENT_SECRET`       | Confidential client credential                                               |
| `--oidc-session-secret`      | `ECHO__OIDC_SESSION_SECRET`      | Secret protecting authorization state; recommended: 64 random hex characters |
| `--oidc-group-claim`         | `ECHO__OIDC_GROUP_CLAIM`         | Claim containing external group names                                        |
| `--trusted-proxy-cidrs`      | `ECHO__TRUSTED_PROXY_CIDRS`      | Trusted immediate proxy peers                                                |
| `--trusted-subject-headers`  | `ECHO__TRUSTED_SUBJECT_HEADERS`  | Optional stable subject headers; required when configured                    |
| `--trusted-username-headers` | `ECHO__TRUSTED_USERNAME_HEADERS` | Verified username header names                                               |
| `--trusted-group-headers`    | `ECHO__TRUSTED_GROUP_HEADERS`    | Verified group header names                                                  |

These settings are mode-specific. An external group allowlist requires the corresponding group claim or trusted group header configuration. Generate and persist the OIDC session secret separately from the receiver encryption key using `openssl rand -hex 32` (64 hexadecimal characters from 32 random bytes). AppKit supplies the OIDC flags and validates the authorization-state configuration; the client secret is issued by the identity provider, not generated by Echo. See [Authentication](authentication.md) for complete examples, Keycloak setup and recovery. The installed binary's help is the authoritative reference for additional AppKit options.

## Resource configuration

Set `--config-directory` (`ECHO__CONFIG_DIRECTORY`) to a dedicated directory of declarative group, secret, receiver and signal YAML resources. See [Declarative resource configuration](resource-configuration.md) for file layout, optional resource revisions, startup loading, SIGHUP reload and managed resource semantics.

## Notifications and appearance

| Flag                     | Purpose                                                                   |
| ------------------------ | ------------------------------------------------------------------------- |
| `--template-directories` | Additional notification template directories; repeat to add more          |
| `--theme-directory`      | Directory of custom theme YAML files                                      |
| `--icon-directory`       | Additional receiver SVG directory (`ECHO__ICON_DIRECTORY`, default empty) |

The icon directory is optional and read once at startup. Place flat `.svg` files in it with lower-case identifiers such as `my-service.svg` (letters, digits and hyphens, at most 64 characters). Display names are derived from filenames. Administrator-provided SVGs use the same validation as receiver uploads (see [Receivers](../guides/receiver.md#notification-events-and-appearance)). SVGs must be well-formed XML with one SVG root in the SVG namespace, at most 256 KiB, 512 elements and 24 levels of nesting, and no DTDs or non-declaration processing instructions. Artwork is preserved, not sanitized. Invalid files, reserved identifiers and duplicates of embedded icons fail startup. Mount the same read-only directory in every replica. Existing embedded artwork is under `icons/` in the source tree; no runtime filesystem access is required for it.

See [Notification templates](../guides/notification-templates.md) and [Secrets](../guides/secrets.md) for deployment-managed credentials. Secret bindings accept ordinary environment variable names or the optional `ECHO__SECRET_*` namespace. Other `ECHO__*` variables are reserved for application configuration.

## Logging

| Flag           | Default  |
| -------------- | -------- |
| `--log-format` | `json`   |
| `--debug`      | Disabled |
| `--access-log` | Disabled |

Enable access logs with `ECHO__ACCESS_LOG=true`. Local Makefile development commands enable them automatically. See [Monitoring and metrics](monitoring.md#access-logging).

## History and delivery policy

Set `ECHO__HISTORY_RETENTION`, `ECHO__NOTIFICATION_RETENTION`, `ECHO__MAINTENANCE_INTERVAL`, `ECHO__DELIVERY_WORKERS`, `ECHO__DELIVERY_MAX_ATTEMPTS`, `ECHO__RETRY_INITIAL_DELAY` and `ECHO__RETRY_MAX_DELAY` to configure operational history retention and retries. See [Operations](operations.md) for delivery defaults and bounds; see [Maintenance](maintenance.md) for retention. Use identical values on every replica.

### Durable ping microbatching

Ordinary success reports share a PostgreSQL transaction by default. The batching settings below apply per ingestion-capable process.

| Flag                      | Environment variable          | Default | Range                            |
| ------------------------- | ----------------------------- | ------- | -------------------------------- |
| `--ingestion-batch-size`  | `ECHO__INGESTION_BATCH_SIZE`  | `64`    | 0–128; zero disables batching    |
| `--ingestion-batch-delay` | `ECHO__INGESTION_BATCH_DELAY` | `2ms`   | 1µs–100ms                        |
| `--ingestion-workers`     | `ECHO__INGESTION_WORKERS`     | `2`     | 1–32                             |
| `--ingestion-queue-size`  | `ECHO__INGESTION_QUEUE_SIZE`  | `4096`  | 1–65536; at least one full batch |

One worker at a time collects requests so that a burst can fill a single batch. Workers still write completed batches concurrently. The oldest request’s time in the queue counts toward the collection delay. A full batch starts immediately. After a batch fills at most one eighth of its capacity, Echo halves the next collection window down to one eighth of the configured delay (minimum 1µs). A half-full or larger batch doubles the window up to the configured delay, and a full batch restores that delay immediately. The delay does not bound total request latency. Choose the worker count with the available database pool in mind. The supplied Compose and Kubernetes examples use these defaults. Set the batch size to `0` to retain the individual synchronous path. See [Performance](../reference/performance.md#recommended-defaults) for the benchmark comparisons and rationale behind the defaults, and [Ingestion tuning](deployment.md#ingestion-tuning) for deployment guidance.

The queue rejects overload with HTTP 503 and `Retry-After: 1`. Successful responses are sent only after PostgreSQL commits with its configured durability settings. Once admitted, a request may commit even if the client disconnects or times out; retries of ordinary unkeyed pings are not exactly-once. After a database statement fails and the shared transaction is confirmed rolled back, requests are retried individually. An ambiguous commit is never retried automatically. Batch processing is bounded by a five-second context, and shutdown stops admission and allows ten seconds for draining before canceling remaining database work. Explicit execution reports and failures retain their synchronous path; locked signals and ordinary pings requiring recovery, pause handling or execution correlation also fall back to that path. Multiple authenticated ordinary reports for the same eligible signal share one runtime state update and one processing timestamp, but each retains its own ping history row. Authentication is checked individually against the locked configuration. Groups requiring lifecycle or execution handling fall back in full, in original request order. Fast-path responses are released after their transaction commits, before fallback processing finishes. Fallbacks in a batch are processed in order by the same worker and share its deadline. Concurrent requests are serialized by PostgreSQL locks, not guaranteed to execute in HTTP arrival order across workers or replicas.
