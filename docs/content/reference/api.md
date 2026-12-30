# REST API

For declarative resource management from the command line, see [echoctl](../echoctl/declarative.md).

## Interactive reference

Browse the [API reference](api-reference.md) for the complete REST API contract, including available operations, request and response schemas, authentication and code examples. The public reference is read-only and does not send API requests.

Open **API documentation** from any personal, group or instance API token page, or visit `/api/docs` after signing in. The reference is served by Echo itself and provides request and response schemas, curl examples, and live request testing. Enter your token in Authentication (the raw token, without the `Bearer ` prefix). Write operations modify real resources. The reference does not persist tokens or use a third-party API proxy.

Download the deployment-specific OpenAPI YAML from `/api/openapi.yaml`. This endpoint accepts a browser session or a valid API token. Both documentation routes respect the application route prefix. The specification contains all versioned REST operations; your token scope and permissions still determine which operations succeed. For example:

```sh
curl -fsS https://echo.example.com/api/openapi.yaml \
  -H "Authorization: Bearer $ECHO_API_TOKEN" -o echo-openapi.yaml
```

## Authentication

Use `Authorization: Bearer $ECHO_API_TOKEN` on `/api/v1` routes. The configured route prefix applies to the API as well. Browser-authenticated API requests are also supported, with the same-origin write check; an explicitly invalid bearer credential never falls back to a browser session. Ping tokens and API tokens are separate credentials. Echo-generated API tokens are 48 characters long, including the `echo_` prefix; see [API tokens](../guides/api-tokens.md).

```sh
curl -fsS https://echo.example.com/api/v1/groups \
  -H "Authorization: Bearer $ECHO_API_TOKEN"
```

```sh
curl -fsS https://echo.example.com/api/v1/groups/hq/signals \
  -H "Authorization: Bearer $ECHO_API_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"title":"Nightly backup","every":"24h","grace_period":"30m","ping_alias":"nightly-backup"}'
```

The [OpenAPI specification](https://github.com/containeroo/echo/blob/main/docs/openapi.yaml) describes the JSON contract. Groups, signals, receivers and secret metadata use GET; creation uses POST; resource configuration replacement uses PUT; deletion uses DELETE. Creation returns the generated immutable ID (or secret name). Signal and group REST history return the most recent 100 ping, missing, restored and runtime warning events. The browser History page additionally includes monitoring starts, explicit failure reports and delivery records; its extended timeline and retry actions are not exposed through API v1. See [History and availability](../guides/history.md) for the browser workflow. Signal intervals and grace periods use Go duration strings, and a cron schedule uses `cron` plus `timezone` instead of `every`. Signals accept optional `description` and `labels` (a string-to-string object). Both are returned by GET; omitting them on a full replacement PUT clears them. See [Signals](../guides/signal.md) for limits. The API returns prefix-free ping paths; prepend the deployment base URL and route prefix when constructing public ping URLs.

Receiver settings (including URLs, headers, credentials, signing keys and notification templates) and secret values are write-only. PUT replaces the full configuration, so clients should retain their desired configuration independently. For receiver updates, `keep_signing_key: true` preserves the previous key. For secured signals, omitting `ping_token` retains the existing digest; new secured signals require a client-provided token of 32–256 URL-safe ASCII characters (letters, digits, `-` and `_`). Generate one with `openssl rand -hex 32` (64 hexadecimal characters). See [Ping authentication](../guides/signal.md#ping-authentication). A personal token cannot read group secret metadata unless its owner is a group member or manager. Group tokens may read metadata in their own group. Group tokens cannot manage global receivers or secrets, and external environment/file bindings remain instance-admin operations.

Token management, credential revelation, user-account mutations, membership changes and signal transfers remain browser-only. Instance read/write tokens can manage groups, group resources and global resources, but cannot grant roles or create additional API tokens. Treat read/write tokens as trusted credentials: receiver editors can configure arbitrary destinations and therefore can use any secret available in their scope.

YAML-managed resources return `managed: true` in metadata. Configuration updates and deletion are forbidden even for administrators. Operational receiver muting remains available; see [Declarative resource configuration](../administration/resource-configuration.md).

## Routes

The paths below are relative to `/api/v1`. Include any deployment route prefix before `/api/v1`. Every `{group}` path parameter accepts either the unique group slug or its immutable UUID, including group metadata, signals, receivers, secrets, history and administrative group mutations. Group list and detail responses return both `id` (UUID) and `slug`. Both identifiers use the same authorization rules and resolve directly without redirects. A display-name change does not change the slug; use the UUID for integrations that must continue working if a slug changes. Signal and receiver `{id}` parameters still use their immutable UUIDs, and secret endpoints use the immutable secret name. Declarative configuration `metadata.adopt-id` remains UUID-only.

For example, both URLs identify the same group when `hq` has the UUID shown below:

```sh
curl -fsS https://echo.example.com/api/v1/groups/hq/signals \
  -H "Authorization: Bearer $ECHO_API_TOKEN"
```

```sh
curl -fsS https://echo.example.com/api/v1/groups/550e8400-e29b-41d4-a716-446655440000/signals \
  -H "Authorization: Bearer $ECHO_API_TOKEN"
```

See the [API reference](api-reference.md) for the complete list of routes and supported HTTP methods.

## Signal metrics

Use `metrics` on signal create and replacement requests. Include every definition you want to keep. Omitting a previously configured metric deletes its history. The following array defines a condition that allows zero failed files.

```json copy=false
[{ "name": "files_failed", "conditions": [{ "operator": "eq", "value": 0 }] }]
```

Send [observations](../guides/signal.md#custom-metrics) to the signal's ping URL with its ping credential.

## Mute an assigned receiver

A signal's `receiver_ids` contains all assignments, while `disabled_receiver_ids` contains only muted assignments. Both fields can be supplied when creating or fully replacing a signal. Omission of `disabled_receiver_ids` on replacement enables every assigned receiver. To change one assignment without replacing the signal, use the idempotent endpoint:

```sh
curl -fsS -X PUT "$BASE/api/v1/groups/hq/signals/$SIGNAL_ID/receivers/$RECEIVER_ID" \
  -H "Authorization: Bearer $ECHO_API_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"enabled":false}'
```

`enabled` must be explicitly supplied. The operation requires group member write access and an existing assignment. It returns 204; an unknown signal or unassigned receiver returns 404. Send `true` to resume future notifications. See [Signals](../guides/signal.md#temporarily-mute-notifications) for cancellation semantics.

## Create a webhook receiver

```sh
curl -fsS "https://echo.example.com/api/v1/groups/hq/receivers" \
  -H "Authorization: Bearer $ECHO_API_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{
    "name": "Operations",
    "kind": "webhook",
    "settings": {
      "url": "https://notifications.example.com/webhook",
      "method": "POST",
      "headers": {"Content-Type": "application/json"}
    }
  }'
```

## Notification templates and response rules

Receiver settings accept `title`, `body`, `vars` (string-to-string map), `preset` (optional editor metadata) and `response` (webhooks only). The API does not apply preset defaults by ID; send the full desired configuration. Response rules use snake-case JSON keys (`status_codes`, `error_pointer`), and `equals` must be the actual JSON value.

```json
{
  "name": "Slack Bot",
  "kind": "webhook",
  "icon": "slack",
  "settings": {
    "url": "https://slack.com/api/chat.postMessage",
    "method": "POST",
    "headers": {
      "Authorization": "Bearer ${slack-token}",
      "Content-Type": "application/json"
    },
    "title": "{{ .SignalTitle }}: {{ .EventLabel }}",
    "body": "{\"channel\": {{ .Vars.channel | json }}, \"text\": {{ .Title | json }}}",
    "vars": { "channel": "C0123456789" },
    "response": {
      "json": { "pointer": "/ok", "equals": true, "error_pointer": "/error" }
    }
  }
}
```

The optional `preset_metadata` object in receiver settings stores the copied editor schema (`name`, `description`, and `vars` definitions). It is write-only, like the other receiver settings. API clients can supply it when creating or replacing a receiver; the `preset` ID alone does not apply preset defaults. All `vars` values remain strings and can contain scoped `${name}` references, for example `"vars": {"channel":"${slack-channel}"}`. References resolve at delivery time; preset constraints are checked against the expanded value. See [Notification templates](../guides/notification-templates.md) for supported metadata fields. The old `subject` field is no longer accepted. Preview and test remain browser-only actions. See [Notification templates](../guides/notification-templates.md) and [Receivers](../guides/receiver.md).

## Responses

Successful GET requests return JSON. Creation returns HTTP 201 and the created identifier. Updates return 200 or 204, depending on the resource. Deletion returns 204. Errors from registered API handlers use JSON problem responses. Unknown routes and unsupported HTTP methods use the standard Go HTTP plain-text 404 and 405 responses; 405 responses include the `Allow` header. Missing, invalid, revoked or expired credentials return 401; insufficient permissions return 403. Invalid input returns 400; unknown resources return 404.

See the OpenAPI specification for the complete schema and operation-specific responses. Do not send API tokens to `/ping` or signal tokens to `/api/v1`.

### Receiver icons

Receiver definitions accept a catalog identifier in `icon` (empty selects the default). To create or replace a custom image, send `"icon": "custom"` together with `"icon_data"` containing base64-encoded SVG, PNG or JPEG bytes. SVG input is structurally validated, not sanitized, and limited to 256 KiB; raster input is limited to 1 MiB; the receiver JSON request body is limited to 2 MiB. Sending `icon: custom` without image bytes retains an existing custom image; choosing a non-custom icon removes it. Receiver responses contain the identifier but never the image bytes. WebP uploads through the browser are converted to PNG before submission.
