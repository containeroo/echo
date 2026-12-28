# Declarative resource configuration

Echo reads deployment configuration from YAML files on the server. To manage resources through the API from a local manifest, see [echoctl declarative configuration](../echoctl/declarative.md).

Set `--config-directory` (`ECHO__CONFIG_DIRECTORY`) to a dedicated read-only directory of desired groups, secrets, receivers and signals. Echo validates and resolves the complete configuration before reconciling it into PostgreSQL at startup. An empty flag disables provisioning without deleting or unlocking previously managed resources.

## Files

See [deploy/configuration](https://github.com/containeroo/echo/tree/main/deploy/configuration) for a working resource layout. File locations do not determine resource identity or ownership. Echo discovers visible `.yaml` and `.yml` files recursively, except the reserved root `templates/` directory. Multiple documents separated by `---` are supported. Hidden entries and directory symlinks are not traversed; YAML aliases and anchors, unknown fields, duplicate keys and duplicate resource identities are rejected. Resource files are limited to 2 MiB each, templates to 256 KiB each, and the snapshot to 16 MiB of resource and referenced template reads and 4096 resource documents.

```text copy=false
resources/
├── groups/
│   └── hq.yaml
├── receivers/
│   └── slack.yaml
├── secrets/
│   └── slack-token.yaml
├── signals/
│   └── prometheus-watchdog.yaml
└── templates/
    ├── slack-title.tmpl
    └── slack-body.tmpl
```

## Resource metadata

All resource documents use `version: 1`, `kind`, `metadata` and `spec`. `metadata.name` is a stable configuration key, not the display title, browser slug or immutable database UUID. Keys contain 1–64 lowercase ASCII letters, digits, underscores or hyphens; `global` is reserved. Signals require `metadata.group`. Receivers and secrets require either `metadata.group` or `metadata.scope: global`, never both. The group value references a group declared in this directory. Groups themselves have neither group nor scope.

Groups, receivers and signals use `spec.title`; omitting it defaults to `metadata.name`. An explicit empty or otherwise invalid title is rejected. The group's entire `spec` may be omitted. Signal ping aliases remain independent of resource names.

### Resource references

Echo resolves references by `metadata.name` within the configuration directory. If a group has `metadata.name: hq`, use `group: hq` under the signal's `metadata`. [Echoctl manifests](../echoctl/declarative.md#resource-references) use the same bare key syntax but resolve references by `key`.

| Reference                           | Echo deployment YAML             | echoctl manifest                                                  |
| ----------------------------------- | -------------------------------- | ----------------------------------------------------------------- |
| Group declared alongside the signal | `metadata.group: hq`             | `group: hq`                                                       |
| Receiver in the signal's group      | `spec.receivers: [slack]`        | `spec.receiver_ids: [slack]`                                      |
| Global receiver                     | `spec.receivers: [global.slack]` | `spec.receiver_ids: [slack]` with `group: global` on the receiver |

## Optional resource revisions

No manifest or revision is required. Echo reconciles changed resources and skips identical effective definitions. To protect an individual group, secret, receiver or signal against stale replicas, set `metadata.revision` to a positive integer:

```yaml
version: 1
kind: Receiver
metadata:
  name: slack
  scope: global
  revision: 2
spec:
  type: webhook
  preset: slack-bot
  settings:
    headers:
      Authorization: Bearer ${slack-token}
  vars:
    channel: C0123456789
```

| Stored revision | Supplied revision | Result                                                              |
| --------------- | ----------------- | ------------------------------------------------------------------- |
| None            | None              | Apply changed settings; otherwise no-op.                            |
| None            | Positive          | Enable revision protection.                                         |
| Positive        | Higher            | Apply changes and advance revision, even if settings are unchanged. |
| Positive        | Same              | No-op if effective settings are identical; otherwise reject.        |
| Positive        | Lower or omitted  | Reject.                                                             |

Revisions are independent of one another. Once enabled for a resource, omitting its revision (including `null`) cannot disable protection. Any conflict rejects the complete reconciliation. Fingerprints include effective preset settings and metadata, referenced template contents and resolved signal ping-token digests; file moves and formatting alone do not change them. Increment only the affected versioned resources when their effective settings change. Roll back an unversioned resource by restoring its previous definition; roll back a versioned resource by publishing the previous definition with a higher revision.

## Groups

```yaml
version: 1
kind: Group
metadata:
  name: hq
spec:
  title: Headquarters
  icon: building
  icon-color: "#5264bd"
```

Choose `folder`, `server`, `database`, `cloud`, `network`, `storage`, `shield`, `users`, `building`, `code`, `container` or `house`. Set `icon-color` to a quoted RGB hex color. Groups that previously used a receiver logo display a folder until you select a group symbol. Omit both fields for the theme’s default folder. Uploaded images are available only for groups managed in the Web UI.

Group memberships and API tokens remain independently managed in the Web UI. Existing groups are not silently adopted by display title.

## Secrets

Declare deployment bindings, not plaintext credentials. The existing secret subsystem resolves receiver credentials at delivery time. See [Secrets](../guides/secrets.md) for binding restrictions.

```yaml
version: 1
kind: Secret
metadata:
  name: slack-token
  scope: global
spec:
  source: env
  binding: ECHO__SECRET_SLACK_TOKEN
---
version: 1
kind: Secret
metadata:
  name: backup-webhook
  group: hq
spec:
  source: file
  binding: backup-webhook
```

`source: file` refers to a filename under `/run/echo-secrets`, not a configuration template. Provision the environment variables and mounted secrets on every replica. Global receivers can reference only global secrets; group receivers can reference only secrets in their own group. Use `${slack-token}` in supported receiver connection fields and template variable values.

## Receivers

The following receiver inherits Slack Bot's endpoint, method, headers, response validation, templates, icon and variable definitions from the existing preset catalog. Only the authorization header and required channel need to be supplied.

```yaml
version: 1
kind: Receiver
metadata:
  name: slack
  scope: global
spec:
  type: webhook
  preset: slack-bot
  settings:
    headers:
      Authorization: Bearer ${slack-token}
  vars:
    channel: C0123456789
```

`spec.type` is `webhook` or `email`; it cannot change after creation. Other optional fields are `title`, `description`, `preset`, `icon`, `skip-missing`, `skip-restored`, `settings`, `templates` and `vars`. Custom uploaded icons are not supported in declarative YAML. See [Receivers](../guides/receiver.md) and [Notification templates](../guides/notification-templates.md).

### Preset inheritance and overrides

Echo uses the same built-in and custom preset catalog as the browser. A preset ID is resolved within the specified receiver type. Later `--template-directories` replace complete earlier presets with the same type and ID. An unknown or incompatible preset rejects the configuration. The selected preset's connection settings, response validation, templates, variable defaults and editor metadata are copied before applying resource overrides.

| Field                               | Override behaviour                                                                                                                                                                                                                  |
| ----------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `icon`, connection strings, port    | Omitted or `null` inherits; explicit empty strings and zero replace the inherited value and undergo normal validation. An empty icon selects the default receiver icon.                                                             |
| `settings.headers`                  | Merge by case-insensitive header name. `{}` clears all inherited headers; a key with `null` removes that header. An empty string is an explicit header value. Case-only duplicate keys in one mapping are rejected.                 |
| `vars`                              | Merge by exact key; `{}` clears inherited variables, `null` as a key's value removes it. Quote string values such as `'false'` and `'0'`. Values can contain scoped `${name}` references; preset types are checked after expansion. |
| `settings.to`                       | Replaces the complete recipient list, including an explicit `[]`.                                                                                                                                                                   |
| `settings.response`                 | Replaces the complete response rule; `{}` clears the inherited rule and restores default HTTP success validation.                                                                                                                   |
| `templates.title`, `templates.body` | Override each source independently; omission inherits. `inline: ''` resets that template to Echo's generic built-in default.                                                                                                        |

For mappings, a `null` mapping itself is treated as omitted; use `{}` to clear it where supported. Explicit values are not a way to bypass required connection fields or preset variable validation. The existing receiver validator checks the complete resolved configuration without sending notifications or reading plaintext notification credentials.

Presets are loaded at process startup, just as for browser-managed receivers. SIGHUP reloads resources and referenced template files using that startup catalog. Restart Echo to load changed custom presets. When upgrading Echo or changing custom presets, increment the receiver revision if it has one and inherited settings, templates or metadata change; unversioned receivers reconcile automatically. The resolved templates, variables, connection settings and generated preset metadata are stored with encrypted receiver settings. Delivery never reloads templates or presets from the configuration directory. Browser and REST receiver management continue to use their existing behaviour.

### Receiver without a preset

Specify the destination explicitly. Without a preset or template override, Echo copies its generic built-in title and body templates into the receiver.

```yaml
version: 1
kind: Receiver
metadata:
  name: backup
  group: hq
spec:
  title: Backup notifications
  type: webhook
  settings:
    url: ${backup-webhook}
    method: POST
    headers:
      Content-Type: application/json
  templates:
    title:
      inline: "{{ .SignalTitle }}: {{ .EventLabel }}"
    body:
      file: templates/backup-body.tmpl
```

For webhooks, `settings` accepts `url`, `method`, `signing-key`, `headers` and `response`. For email, the connection fields are `host`, `port`, `user`, `password`, `from`, `to` and `tls`. Response validation uses the existing `status-codes`, `text` and `json` rules.

### Email receiver

```yaml
version: 1
kind: Receiver
metadata:
  name: mail
  scope: global
spec:
  title: Operations email
  type: email
  preset: default
  settings:
    host: smtp.example.com
    port: 587
    tls: starttls
    from: echo@example.com
    to:
      - ops@example.com
  vars:
    title_prefix: "[Echo]"
```

When authentication is required, set `settings.user` and `settings.password` using named secrets in the receiver's scope.

### Template files and inline overrides

Each template source must specify exactly one of `inline` and `file`. Override only the title, only the body or both. The other template remains inherited from the preset or the generic fallback.

```yaml
templates:
  title:
    inline: "{{ .SignalTitle }}: {{ .EventLabel }}"
  body:
    file: templates/slack-body.tmpl
```

Paths are relative to the configuration directory, not the declaring YAML file or process working directory. Absolute paths, traversal components, URLs and escaping symlinks are rejected. Use `templates/` for template files; `.yaml` and `.yml` template files must be inside this reserved directory so resource discovery cannot interpret them as documents. Files must be readable, regular, nonempty UTF-8 files within the template size limit. Templates use the existing Go template syntax and helper functions. An invalid template rejects the complete snapshot. The loader reads templates from the same pinned Kubernetes projection as resource documents.

For a Slack Bot receiver, the channel can also be supplied through a secret in the receiver's scope:

```yaml
vars:
  channel: ${slack-channel}
```

Provision a corresponding `Secret` resource named `slack-channel`. The reference, not its value, participates in the configuration fingerprint. Rotating the value behind an unchanged secret binding does not require changing the receiver or its configuration revision. Delivery and manual receiver tests resolve the current value; preview uses a sample. Use `.Vars.channel` in templates rather than embedding `${slack-channel}` directly in template source.

## Signals

An interval signal can omit the title, retaining the configuration key as its display title:

```yaml
version: 1
kind: Signal
metadata:
  name: prometheus-watchdog
  group: hq
spec:
  ping-alias: prometheus-watchdog
  schedule:
    every: 15m
    grace-period: 1m
  receivers:
    - global.slack
```

A cron signal can enable detailed execution monitoring:

```yaml
version: 1
kind: Signal
metadata:
  name: postgres-backup
  group: hq
spec:
  title: PostgreSQL backup
  description: Daily PostgreSQL backup
  schedule:
    cron: "0 2 * * *"
    timezone: Europe/Zurich
    grace-period: 15m
  execution:
    max-runtime: 2h
    runtime-warning: 30m
    degradation-percent: 50
    degradation-minimum: 10s
    degradation-consecutive: 3
    heartbeat-timeout: 2m
    progress-timeout: 10m
    failure-messages: true
    success-summaries: true
  receivers:
    - backup
    - global.slack
  labels:
    environment: production
```

The optional degradation fields enable [automatic runtime degradation detection](../guides/signal.md#automatic-runtime-degradation-detection). A zero or omitted percentage disables it; both percentage and duration thresholds must be met.

Unqualified receiver keys resolve within the signal's group; `global.` selects global receivers. All referenced receivers must be declared in the directory. Durations use Go duration syntax. `start-immediately: true` arms only a newly created signal; updates and adoption do not rearm existing signals. Omitting `ping-alias` leaves only the UUID-based ping URL, as in the cron example.

To secure a signal, add the following within `spec`:

```yaml
ping-token:
  source: env
  binding: ECHO__SECRET_POSTGRES_PING_TOKEN
```

The token must resolve during provisioning to a valid 32–256-character URL-safe credential. Echo stores its existing SHA-256 digest, not the raw token. Coordinate rotation with the monitored workload and increment the signal revision if it has one. Omitting the binding makes the signal unsecured; explicitly retain credentials when adopting a secured signal.

### Signal metrics

Add `metrics` under the signal's `spec`, alongside `schedule` and `execution`. This example alerts if two consecutive reports have no processed files. See [Custom metrics](../guides/signal.md#custom-metrics) for reporting and retention.

```yaml copy=false
metrics:
  - name: files_processed
    unit: files
    conditions:
      - operator: gt
        value: 0
        consecutive: 2
```

## Applying and reloading

Reconciliation runs in one PostgreSQL transaction in dependency order: groups, secrets, receivers, signals. Invalid resources, conflicting revisions and missing required dependencies reject the complete snapshot. Startup fails on invalid configuration; failed reloads retain the last committed state. Unchanged resources are not rewritten. Updates preserve UUIDs, browser slugs, history, pause state, active executions, last successful ping and existing muted assignments. Schedule changes recalculate scheduling as usual. New receiver assignments start enabled.

There is no automatic filesystem watcher. Publish complete directory snapshots rather than modifying files during a reload. Reload explicitly with SIGHUP; SIGINT and SIGTERM retain their normal shutdown behaviour. All replicas sharing PostgreSQL must use consistent desired resources and preset catalogs. For unversioned resources, the last successful reconciliation wins; an old replica restarting during a rolling update can overwrite a newer definition. Enable resource revisions for definitions that need stale-write protection. The database serializes reconciliation with ordinary mutations.

### Docker

For Compose, add these settings to the existing Echo service (alongside its database and authentication configuration):

```yaml
services:
  echo:
    environment:
      ECHO__CONFIG_DIRECTORY: /etc/echo/resources
      ECHO__SECRET_SLACK_TOKEN: ${SLACK_TOKEN}
    volumes:
      - ./resources:/etc/echo/resources:ro
      - ./notification-secrets:/run/echo-secrets:ro
```

Supply `SLACK_TOKEN` securely and create `notification-secrets/backup-webhook` if using the example backup receiver. Reload without restarting the container:

```sh
docker compose kill --signal=HUP echo
```

### Kubernetes and Flux

Use a hash-named ConfigMap from Kustomize's `configMapGenerator`. ConfigMap keys cannot contain `/`, so assign flat keys and explicitly map them to nested paths in the volume. Include every resource and referenced template in the generator. For the directory layout above, a `kustomization.yaml` beside `resources/` can contain:

```yaml
configMapGenerator:
  - name: echo-resources
    files:
      - group-hq.yaml=resources/groups/hq.yaml
      - receiver-slack.yaml=resources/receivers/slack.yaml
      - secret-slack-token.yaml=resources/secrets/slack-token.yaml
      - signal-watchdog.yaml=resources/signals/prometheus-watchdog.yaml
      - slack-title.tmpl=resources/templates/slack-title.tmpl
      - slack-body.tmpl=resources/templates/slack-body.tmpl
```

In the Echo Deployment's pod template, add the following container configuration and volume:

```yaml
spec:
  containers:
    - name: echo
      env:
        - name: ECHO__CONFIG_DIRECTORY
          value: /etc/echo/resources
        - name: ECHO__SECRET_SLACK_TOKEN
          valueFrom:
            secretKeyRef:
              name: echo-notifications
              key: slack-token
      volumeMounts:
        - name: resources
          mountPath: /etc/echo/resources
          readOnly: true
  volumes:
    - name: resources
      configMap:
        name: echo-resources
        items:
          - key: group-hq.yaml
            path: groups/hq.yaml
          - key: receiver-slack.yaml
            path: receivers/slack.yaml
          - key: secret-slack-token.yaml
            path: secrets/slack-token.yaml
          - key: signal-watchdog.yaml
            path: signals/prometheus-watchdog.yaml
          - key: slack-title.tmpl
            path: templates/slack-title.tmpl
          - key: slack-body.tmpl
            path: templates/slack-body.tmpl
```

Reference the ConfigMap by name in the same Kustomize build; its content hash triggers a rollout when resources change. For a preset-only configuration, omit the template keys and paths. Do not use `subPath` for projected files when reloading in place. The loader pins the `..data` projection before reading files, so a projection switch cannot silently mix two snapshots. Keep credentials in Kubernetes Secrets, not ConfigMaps.

## Ownership and adoption

File-managed resources display a managed indicator in the Web UI and return `managed: true` in REST metadata. Browser and API callers, including administrators, cannot edit or delete managed configuration. Group membership management, independently created resources, receiver tests, signal reports, pauses, resumes and temporary receiver muting remain available.

Open a managed signal by name to inspect it in the signal editor. Follow Monitoring overview for its health, executions and activity. Open a managed receiver by name in the receiver list, or follow its link from a signal overview. Group viewers can inspect its scope, type and notification events. Users with settings access in the owning scope can also inspect message templates and delivery options. The read-only view shows webhook header names and signing status while keeping header values, signing keys and destination URLs hidden.

To adopt an existing group, receiver or signal, provide its immutable UUID as `metadata.adopt-id`. A slug is not accepted. The existing resource must be unmanaged and belong to the declared scope. For example:

```yaml
version: 1
kind: Group
metadata:
  name: hq
  adopt-id: 550e8400-e29b-41d4-a716-446655440000
spec:
  title: Headquarters
```

To adopt an existing secret by its scoped name, set `metadata.adopt: true` and supply the complete deployment binding. Adoption replaces desired configuration, so include aliases, credentials and receiver assignments that must be retained. Subsequent definitions can omit the adoption directive. Resources are never matched implicitly by display title or slug.

Removing a resource document does not delete or unlock its resource. An empty directory leaves existing resources intact. There is no automatic pruning or deletion.
