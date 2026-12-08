# Configuration

Echo uses command-line flags and environment variables. Flags use kebab-case; the corresponding environment variables use the `ECHO__` prefix and uppercase underscore-separated names. Use `./echo --help` (or `go run ./cmd/echo --help`) for the complete reference of the installed version.

## Server and database

| Flag                          | Environment variable              | Purpose                                                   |
| ----------------------------- | --------------------------------- | --------------------------------------------------------- |
| `--listen-address`            | `ECHO__LISTEN_ADDRESS`            | Application listener, default `127.0.0.1:8080`            |
| `--management-listen-address` | `ECHO__MANAGEMENT_LISTEN_ADDRESS` | Operational listener, default `127.0.0.1:8081`            |
| `--public-url`                | `ECHO__PUBLIC_URL`                | Browser-visible URL, default `http://127.0.0.1:8080`      |
| `--metrics`                   | `ECHO__METRICS`                   | Optional Prometheus instrumentation (disabled by default) |
| `--route-prefix`              | `ECHO__ROUTE_PREFIX`              | Optional application path prefix                          |
| `--database-url`              | `ECHO__DATABASE_URL`              | PostgreSQL connection URL                                 |
| `--database-max-conns`        | `ECHO__DATABASE_MAX_CONNS`        | Maximum connections; zero selects driver defaults         |
| `--database-min-idle-conns`   | `ECHO__DATABASE_MIN_IDLE_CONNS`   | Minimum idle connections                                  |
| `--setup-token`               | `ECHO__SETUP_TOKEN`               | Initial administrator setup token, at least 32 characters |
| `--receiver-encryption-key`   | `ECHO__RECEIVER_ENCRYPTION_KEY`   | Required literal 32-byte encryption key                   |

Use HTTPS for production public URLs. Mount the application listener behind your reverse proxy, and restrict the management listener to internal monitoring. Keep the database URL and encryption key in a secret store.

```sh
openssl rand -base64 24
```

The generated 32-character ASCII string is used directly as the AES-256 key (192 bits of randomness); Echo does not decode it. Generate the encryption key once. All replicas must use the same value. Changing it without migrating encrypted data makes existing credentials unreadable.

Set pool limits with the database flags, or use pgx connection URL parameters when the flags are zero. Keep enough connections available for concurrent HTTP operations and background work.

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

| Flag                         | Environment variable             | Purpose                                                   |
| ---------------------------- | -------------------------------- | --------------------------------------------------------- |
| `--oidc-issuer`              | `ECHO__OIDC_ISSUER`              | OpenID Connect issuer URL                                 |
| `--oidc-client-id`           | `ECHO__OIDC_CLIENT_ID`           | Registered client identifier                              |
| `--oidc-client-secret`       | `ECHO__OIDC_CLIENT_SECRET`       | Confidential client credential                            |
| `--oidc-session-secret`      | `ECHO__OIDC_SESSION_SECRET`      | Secret protecting authorization state                     |
| `--oidc-group-claim`         | `ECHO__OIDC_GROUP_CLAIM`         | Claim containing external group names                     |
| `--trusted-proxy-cidrs`      | `ECHO__TRUSTED_PROXY_CIDRS`      | Trusted immediate proxy peers                             |
| `--trusted-subject-headers`  | `ECHO__TRUSTED_SUBJECT_HEADERS`  | Optional stable subject headers; required when configured |
| `--trusted-username-headers` | `ECHO__TRUSTED_USERNAME_HEADERS` | Verified username header names                            |
| `--trusted-group-headers`    | `ECHO__TRUSTED_GROUP_HEADERS`    | Verified group header names                               |

These settings are mode-specific. An external group allowlist requires the corresponding group claim or trusted group header configuration. Generate and persist the OIDC session secret separately from the receiver encryption key. See [Authentication](authentication.md) for complete examples, Keycloak setup and recovery. The installed binary's help is the authoritative reference for additional AppKit options.

## Notifications and appearance

| Flag                     | Purpose                                                                   |
| ------------------------ | ------------------------------------------------------------------------- |
| `--template-directories` | Additional notification template directories; repeat to add more          |
| `--theme-directory`      | Directory of custom theme YAML files                                      |
| `--icon-directory`       | Additional receiver SVG directory (`ECHO__ICON_DIRECTORY`, default empty) |

The icon directory is optional and read once at startup. Place flat `.svg` files in it with lower-case identifiers such as `my-service.svg` (letters, digits and hyphens, at most 64 characters). Display names are derived from filenames. Administrator-provided SVGs use the same validation as receiver uploads (see [Receivers](receivers.md#notification-events-and-appearance)). SVGs must be well-formed XML with one SVG root in the SVG namespace, at most 256 KiB, 512 elements and 24 levels of nesting, and no DTDs or non-declaration processing instructions. Artwork is preserved, not sanitized. Invalid files, reserved identifiers and duplicates of embedded icons fail startup. Mount the same read-only directory in every replica. Existing embedded artwork is under `icons/` in the source tree; no runtime filesystem access is required for it.

See [Notification templates](notification-templates.md) and [Secrets](secrets.md) for deployment-managed credentials. `ECHO_SECRET_*` variables are dedicated named secret sources, not ordinary Echo flags.

## Logging

| Flag           | Default  |
| -------------- | -------- |
| `--log-format` | `json`   |
| `--debug`      | Disabled |
| `--access-log` | Disabled |

Enable access logs with `ECHO__ACCESS_LOG=true`. Local Makefile development commands enable them automatically. See [Monitoring and metrics](monitoring.md#access-logging).

## History and delivery policy

Set `ECHO__HISTORY_RETENTION`, `ECHO__NOTIFICATION_RETENTION`, `ECHO__MAINTENANCE_INTERVAL`, `ECHO__DELIVERY_WORKERS`, `ECHO__DELIVERY_MAX_ATTEMPTS`, `ECHO__RETRY_INITIAL_DELAY` and `ECHO__RETRY_MAX_DELAY` to configure operational history retention and retries. See [Operations](operations.md) for delivery defaults and bounds; see [Maintenance](maintenance.md) for retention. Use identical values on every replica.
