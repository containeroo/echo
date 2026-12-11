# Declarative resource configuration

Set `--config-directory` (or `ECHO__CONFIG_DIRECTORY`) to a dedicated read-only directory containing the desired groups, secrets, receivers and signals. Echo loads the directory at startup and reconciles it into PostgreSQL before starting listeners and workers. An empty flag disables provisioning without deleting or unlocking previously managed resources. This is separate from deployment flags, authentication and account management.

## Files and revision

See `deploy/configuration/` for a complete example. Files can be organized into subdirectories; paths have no resource semantics. Echo discovers `.yaml` and `.yml` files recursively, ignores hidden entries, accepts multiple YAML documents separated by `---`, and rejects duplicate resource keys, unknown fields, unsupported kinds and invalid references. Files are limited to 2 MiB each, 16 MiB total and 4096 documents. Spec aliases and anchors are not supported. Files must be regular files within the root; Kubernetes projected volume snapshots are supported. Directory symlinks are not traversed. Publish a complete directory snapshot rather than modifying files while a reload is in progress.

Every configuration directory must contain exactly one manifest (its filename is arbitrary):

```yaml
version: 1
kind: Configuration
revision: 1
```

Increment `revision` whenever changing the desired configuration or a resolved signal ping token. This revision covers the entire directory, not each file. An identical revision and identical typed configuration is a no-op. A lower revision or changed configuration with the same revision is rejected. To roll back, publish the previous desired definitions with a new, higher revision. Use the same configuration on every replica; the shared PostgreSQL organization lock serializes reconciliation with ordinary resource mutations. Upgrade all replicas to a version supporting provisioning before enabling it.

## Groups

```yaml
version: 1
kind: Group
name: infrastructure
spec:
  name: Infrastructure
```

The top-level `name` is a stable configuration key, distinct from the editable display name, browser slug and immutable UUID. Resource keys contain 1–64 lowercase ASCII letters, digits, underscores or hyphens; `global` is reserved. Declare each owning group in the directory. Existing groups are not silently adopted by display name. Group memberships and API tokens remain independently managed through the existing Web UI.

## Secrets

```yaml
version: 1
kind: Secret
name: slack-token
group: infrastructure
spec:
  source: env
  binding: ECHO__SECRET_SLACK_TOKEN
```

Use `scope: global` instead of `group` for global secrets. `source: file` registers a filename under `/run/echo-secrets`. The existing secret subsystem resolves these credentials during notification delivery. The configuration contains the complete environment variable name or mounted filename, not its plaintext value. Environment bindings follow the restrictions described in [Secrets](secrets.md). Only `env` and `file` sources are accepted for declarative secrets. Set the environment variable or mount the file on every replica. Do not commit literal credentials in receiver definitions. Existing secret reference syntax `${slack-token}` remains unchanged.

## Receivers

```yaml
version: 1
kind: Receiver
name: slack
group: infrastructure
spec:
  name: Slack
  kind: webhook
  icon: slack
  settings:
    url: https://slack.com/api/chat.postMessage
    method: POST
    headers:
      Authorization: Bearer ${slack-token}
      Content-Type: application/json
    title: "{{ .SignalTitle }}: {{ .EventLabel }}"
    body: |
      {"channel": "C0123456789", "text": {{ .Title | json }}}
    response:
      json:
        pointer: /ok
        equals: true
```

Use `scope: global` for global receivers. `spec` accepts `name`, `description`, `kind`, `icon`, `skip-missing`, `skip-restored` and `settings`. Settings are the complete existing webhook or email definition, including `signing-key`, `headers`, `host`, `port`, `user`, `password`, `from`, `to`, `tls`, `title`, `body`, `vars`, `preset`, `preset-metadata` and `response`. YAML uses kebab-case. Preset IDs do not apply defaults; specify the full settings. The receiver type cannot change after creation, and custom image uploads are not supported by this YAML format. See [Receivers](receivers.md) for delivery options and [Notification templates](notification-templates.md) for template variables.

## Signals

```yaml
version: 1
kind: Signal
name: postgres-backup
group: infrastructure
spec:
  title: PostgreSQL backup
  description: Daily PostgreSQL backup
  ping-alias: postgres-backup
  schedule:
    cron: "0 2 * * *"
    timezone: Europe/Zurich
    grace-period: 15m
  execution:
    max-runtime: 2h
    runtime-warning: 30m
    heartbeat-timeout: 2m
    progress-timeout: 10m
    failure-messages: true
    success-summaries: true
  receivers:
    - slack
    - global.operations
  labels:
    environment: production
```

Declare referenced receivers in the same directory. Unqualified receiver keys resolve within the signal's group; `global.` selects global receivers. Use `schedule.every: 24h` instead of `cron` and `timezone` for interval scheduling. All durations use Go duration syntax. `start-immediately: true` arms a newly created signal; updates and adoption do not rearm existing signals. Omit `ping-alias` to use only the UUID. To secure a signal, add the following within `spec`:

```yaml
ping-token:
  source: env
  binding: ECHO__SECRET_POSTGRES_PING_TOKEN
```

The token must resolve during provisioning to a valid 32–256-character URL-safe credential. Echo stores its existing SHA-256 digest, not the raw token. Coordinate rotation with the monitored workload and increment the configuration revision. Omitting the binding makes the signal unsecured; when adopting a secured signal, explicitly retain its credential by supplying the appropriate binding.

## Applying and reloading

All files are decoded before database writes. Reconciliation runs in one transaction in dependency order: groups, secrets, receivers, signals. Conflicts, invalid receiver settings or missing required references reject the complete snapshot. Startup fails on an invalid configuration; a failed reload keeps the last committed configuration. Unchanged resources are not rewritten. Updates preserve UUIDs, browser slugs, history, pause state, active executions, last successful ping and existing muted receiver assignments; changes to schedules recalculate scheduling as usual. New receiver assignments start enabled.

To reload explicitly without restarting, send SIGHUP to the Echo process:

```sh
docker kill --signal=HUP echo
```

There is no automatic filesystem watcher. SIGINT and SIGTERM retain their normal shutdown behaviour. Reload attempts are serialized in each process and coordinated across replicas by the database. Successful logs include the revision and counts of created, updated and unchanged resources; rejected reloads log a safe diagnostic.

For Kubernetes and Flux, prefer a hash-named ConfigMap from Kustomize's `configMapGenerator`:

```yaml
configMapGenerator:
  - name: echo-resources
    files:
      - resources/configuration.yaml
      - resources/groups.yaml
      - resources/secrets.yaml
      - resources/receivers.yaml
      - resources/signals.yaml
```

In the Deployment, set `ECHO__CONFIG_DIRECTORY=/etc/echo/resources` and mount the ConfigMap read-only at that path. Reference `echo-resources` by name in the same Kustomize build; its content hash triggers a rollout when resources change. Do not use `subPath` for projected files if you intend to reload them in place. Keep secret values in Kubernetes Secrets or your existing secret management system.

## Ownership and adoption

File-managed resources display a managed indicator in the Web UI and return `managed: true` in REST metadata. Configuration mutations and deletion are rejected for browser and API callers, including administrators. Group membership management, manual resource creation within managed groups, receiver tests, signal reports, pauses, resumes and temporary receiver muting remain available.

To migrate existing groups, signals or receivers without losing IDs or history, specify `adopt-id: <existing-uuid>` in the document envelope. Unlike REST API group paths, `adopt-id` accepts only an immutable UUID, not a slug. The existing resource must be unmanaged and in the declared owner scope. To adopt an existing secret by its immutable scoped name, specify `adopt: true`. Adoption replaces its desired configuration, so supply the complete settings (including aliases and credential bindings). After adoption, future revisions can omit the adoption directive. Resources are never matched implicitly by display name or browser slug. Receiver and signal titles need not be unique, so explicitly adopt existing resources instead of creating a second resource with the same title.

Removing a resource document does not delete or unlock that resource. There is deliberately no pruning, automatic deletion, unmanage operation or Web UI import in this first implementation. A directory containing only the revision manifest is valid and leaves existing resources intact.
