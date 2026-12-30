# Declarative configuration

Echoctl can validate a desired manifest locally, preview changes, reconcile resources via Echo's existing versioned REST API and export resource metadata. No new Echo server endpoints are required. This workflow manages API-owned resources; it does not replace Echo's [deployment-managed YAML configuration](../administration/resource-configuration.md). Deployment-managed objects cannot be modified or pruned through echoctl.

## Connection

Install [echoctl](overview.md) and create a [management API token](../guides/api-tokens.md) in Echo. Use an instance read/write token to manage groups or global resources; for group-scoped resources, use an appropriately scoped read/write group or personal token. `plan` and `export` only read metadata and can use read-only tokens with the relevant scope. Planning cannot guarantee that a token has write permission.

```sh
export ECHOCTL__API_URL=https://echo.example.com
export ECHOCTL__API_TOKEN="$(cat /run/secrets/echo-api-token)"
```

The deployment URL includes any configured route prefix, but not `/api/v1`. Management credentials are independent of ping credentials. HTTP is permitted by default only for `localhost`, `127.0.0.1` and `::1`, matching the reporting SDK; use HTTPS otherwise or explicitly opt in to insecure HTTP. Redirects are not followed and ambiguous mutations are not automatically retried.

| Flag                    | Environment variable           | Default                               |
| ----------------------- | ------------------------------ | ------------------------------------- |
| `--api-url`             | `ECHOCTL__API_URL`             | Required                              |
| `--api-token`           | `ECHOCTL__API_TOKEN`           | Required                              |
| `--api-timeout`         | `ECHOCTL__API_TIMEOUT`         | `15s` per request                     |
| `--allow-insecure-http` | `ECHOCTL__ALLOW_INSECURE_HTTP` | `false`                               |
| `--file`                | `ECHOCTL__FILE`                | Required for validate, plan and apply |
| `--state`               | `ECHOCTL__STATE`               | `.echoctl-state.json`                 |

## Desired manifest

Use one YAML or JSON document with `version: 1`, a `resources` list and an optional `prune` list. Each resource has a unique local `key`, `kind`, optional existing `id`, a scope where appropriate and a `spec` using the input field names from Echo's [REST API](../reference/api.md). The manifest format differs from deployment YAML because the REST API has no equivalent for presets, file bindings or server reconciliation.

```yaml
version: 1
resources:
  - key: infrastructure
    kind: Group
    spec:
      name: Infrastructure

  - key: backup-webhook-secret
    kind: Secret
    group: infrastructure
    spec:
      name: backup-webhook
      source: encrypted
    value_from_env:
      value: BACKUP_WEBHOOK_URL

  - key: backup-notifications
    kind: Receiver
    group: infrastructure
    spec:
      name: Backup notifications
      kind: webhook
      settings:
        url: "${backup-webhook}"
        method: POST

  - key: nightly-backup
    kind: Signal
    group: infrastructure
    spec:
      title: Nightly backup
      every: 24h
      grace_period: 15m
      ping_alias: nightly-backup
      max_runtime: 2h
      failure_messages: true
      secure: true
      receiver_ids: [backup-notifications]
    value_from_env:
      ping_token: BACKUP_PING_TOKEN
```

Set `BACKUP_WEBHOOK_URL` and `BACKUP_PING_TOKEN` in the environment from your secret store before validation or application. The ping token must satisfy Echo's 32–256-character token policy. Do not place raw credentials in version control. `value_from_env` injects a value into a selected field; it does not interpret arbitrary strings, run shell commands or expand Echo's `${name}` receiver references. Supported paths are `value` for secrets, `ping_token` for signals, and `settings.url`, `settings.signing_key`, `settings.user`, `settings.password`, `settings.headers.<name>` and `settings.vars.<name>` for receivers. Do not also specify a literal value for the selected field.

## Resource references

Reference another resource in the same manifest by its `key`. In the example above, `group: infrastructure` selects the group with `key: infrastructure`, and `receiver_ids: [backup-notifications]` assigns the receiver with that key. Echoctl resolves these keys to UUIDs during reconciliation. It never looks up a group or receiver by display name or slug.

| Group field                                     | Meaning                                                                        |
| ----------------------------------------------- | ------------------------------------------------------------------------------ |
| `group: infrastructure`                         | Use the group declared with `key: infrastructure` in this manifest.            |
| `group: "018f1234-5678-4000-8000-000000000001"` | Use an existing group by its lowercase UUID without managing the group itself. |
| `group: global`                                 | Create or manage a global receiver or secret. Signals must belong to a group.  |

Omit `group` on a `Group` resource. Resource keys must be unique across the manifest. Use 1–64 lowercase ASCII letters, digits, underscores or hyphens. The word `global` and UUIDs are reserved.

A signal's `receiver_ids` and `disabled_receiver_ids` accept receiver keys and existing receiver UUIDs. A receiver declared in the manifest must be global or have the same `group` value as the signal. Use the same spelling on both resources, even if a UUID and a key identify the same group.

To migrate an existing manifest, remove the leading `@` from group and receiver references, including disabled receivers. For example, change `group: "@infrastructure"` to `group: infrastructure` and `receiver_ids: ["@slack"]` to `receiver_ids: [slack]`. The old syntax fails validation. Keep secret placeholders such as `${backup-webhook}` unchanged.

## Existing resources

To explicitly update an existing resource, set its `id` to the immutable UUID (or the immutable name for a secret). Echoctl does not adopt resources by display name, slug or alias. Explicitly addressed existing resources are not added to local creation ownership and cannot be pruned through that state. To retain an existing secured signal's token, omit `ping_token` while keeping `secure: true`; newly created secured signals need a token. Full replacement settings are required for receivers; `keep_signing_key: true` is available for eligible updates. Secrets require their value and original source; update requests rotate only the value.

## Validate, plan and apply

```sh
echoctl validate --file resources.yaml
echoctl plan --file resources.yaml
echoctl apply --file resources.yaml
```

`validate` checks the document structure, local references, common field types, duration syntax, basic cron shape and credential inputs without contacting Echo. Echo remains authoritative for complete cron expressions, templates, notification settings, permissions, uniqueness and other server-side rules. `plan` performs read-only identity, ownership and scope checks and displays create, update, unchanged and delete operations without printing input values. It detects unchanged groups and signals using observable fields. Supplied ping tokens, receiver settings and secret values are write-only; their equality cannot be verified, so those resources are conservatively replaced or rotated. The manifest uses full replacement semantics, including receiver assignments and their muted state. `start_immediately` is only applied when creating a signal.

`apply` builds a fresh plan, prints it, then executes the mutations in dependency order: groups, secrets, receivers and signals. A failed operation stops the sequence. Existing resources are replaced, not recreated. Each REST mutation has its own server transaction; this workflow is **not atomic across resources** and cannot guarantee that a successful plan will apply. Earlier operations may have committed when a later operation fails. Do not run other writers concurrently against the same resources.

## Local state and recovery

Echoctl stores IDs of resources it creates in `.echoctl-state.json` (or the path supplied with `--state`). Use a dedicated state file for each stack and Echo deployment; keep it private and backed up. It contains identity metadata, not tokens, passwords, payloads or credential hashes. A local lock prevents concurrent applies against the same file. It does not coordinate independent machines or separate state files.

Before sending a creation request, echoctl atomically records a pending entry. If the response is lost or saving the returned ID fails, later plans and applies stop rather than retrying the POST blindly. Inspect Echo using the browser or `export`. If the resource was created, recover its exact ID in the pending state entry and remove `pending`; if you have confirmed that no resource was created, remove the pending entry. Back up the state file before manual recovery. Never guess a resource ID. If an interrupted process leaves a `.lock` directory, remove it only after confirming no apply is running. Deleting state may lead to duplicate resources; it is not a reset or a way to adopt existing resources.

Echoctl also records a deletion before sending it. If the result is uncertain, rerun the same prune: an absent resource is recorded as deleted, and a still-present UUID-addressed resource can be retried. If a secret with the same name exists, echoctl stops because the name may have been reused. Inspect the secret and state before manually resolving that entry; do not retry a deletion until you have confirmed ownership. State files are limited to 2 MiB, including deletion tombstones. Use separate state files for independent stacks to leave room for future operations.

## Explicit pruning

Removing a resource from `resources` alone never deletes it. To delete a resource previously created by this state, remove its desired definition and list its local key under `prune`:

```yaml
version: 1
resources: []
prune:
  - nightly-backup
```

```sh
echoctl plan --file resources.yaml
echoctl apply --file resources.yaml --prune
```

Only explicitly selected, state-owned resources can be deleted. Unknown keys, desired keys and deployment-managed resources are rejected. Completed deletions are retained as tombstones so repeating the same manifest does not delete another object. Pruning runs in reverse dependency order after desired writes. A desired signal cannot reference a receiver selected for pruning. Removing a signal permanently removes its history; removing a receiver can detach it from other signals. Echo refuses deletion of referenced secrets. Secret names can be reused outside echoctl, so verify ownership if a secret was independently deleted or recreated. Group deletion is permitted only when all its signals, owned receivers and secrets are explicitly selected for pruning, and their absence is rechecked before deletion. Group deletion also removes memberships and group tokens. These are separate API operations, not an atomic cascade guard; avoid concurrent changes and inspect the plan before enabling pruning.

## Export

```sh
echoctl export > inventory.json
echoctl export --group 550e8400-e29b-41d4-a716-446655440000 > group.json
echoctl export --global > instance.json
```

The JSON inventory includes only documented readable group, signal, receiver and secret metadata. The default exports all groups visible to the token; `--group` selects one immutable group UUID and `--global` additionally requests administrator-only global resources. The inventory is **not an apply manifest or a backup**. Echo omits receiver delivery settings, secret values or ping credentials. Keep original desired definitions and credentials separately, and back up the server database for disaster recovery.
