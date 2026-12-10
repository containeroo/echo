# REST API

## Interactive reference

Open **API documentation** from any personal, group or instance API token page, or visit `/api/docs` after signing in. The reference is served by Echo itself and provides request and response schemas, curl examples, and live request testing. Enter your token in Authentication (the raw token, without the `Bearer ` prefix). Write operations modify real resources. The reference does not persist tokens or use a third-party API proxy.

Download the deployment-specific OpenAPI YAML from `/api/openapi.yaml`. This endpoint accepts a browser session or a valid API token. Both documentation routes respect the application route prefix. The specification contains all versioned REST operations; your token scope and permissions still determine which operations succeed. For example:

```sh
curl -fsS https://echo.example.com/api/openapi.yaml \
  -H "Authorization: Bearer $ECHO_API_TOKEN" -o echo-openapi.yaml
```

## Authentication

Use `Authorization: Bearer $ECHO_API_TOKEN` on `/api/v1` routes. The configured route prefix applies to the API as well. Browser-authenticated API requests are also supported, with the same-origin write check; an explicitly invalid bearer credential never falls back to a browser session. Ping tokens and API tokens are separate credentials. Echo-generated API tokens are 48 characters long, including the `echo_` prefix; see [API tokens](api-tokens.md).

```sh
curl -fsS https://echo.example.com/api/v1/groups \
  -H "Authorization: Bearer $ECHO_API_TOKEN"

curl -fsS https://echo.example.com/api/v1/groups/"$GROUP_ID"/signals \
  -H "Authorization: Bearer $ECHO_API_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"title":"Nightly backup","every":"24h","grace_period":"30m","ping_alias":"nightly-backup"}'
```

The [OpenAPI specification](https://github.com/containeroo/echo/blob/main/docs/openapi.yaml) describes the JSON contract. Groups, signals, receivers and secret metadata use GET; creation uses POST; resource configuration replacement uses PUT; deletion uses DELETE. Creation returns the generated immutable ID (or secret name). Signal and group REST history return the most recent 100 ping, missing and restored events. The browser History page additionally includes monitoring starts, explicit failure reports and delivery records; its extended timeline and retry actions are not exposed through API v1. See [History and availability](history.md) for the browser workflow. Signal intervals and grace periods use Go duration strings, and a cron schedule uses `cron` plus `timezone` instead of `every`. Signals accept optional `description` and `labels` (a string-to-string object). Both are returned by GET; omitting them on a full replacement PUT clears them. See [Signals](signals.md) for limits. The API returns prefix-free ping paths; prepend the deployment base URL and route prefix when constructing public ping URLs.

Receiver settings (including URLs, headers, credentials, signing keys and notification templates) and secret values are write-only. PUT replaces the full configuration, so clients should retain their desired configuration independently. For receiver updates, `keep_signing_key: true` preserves the previous key. For secured signals, omitting `ping_token` retains the existing digest; new secured signals require a client-provided token of 32–256 URL-safe ASCII characters (letters, digits, `-` and `_`). Generate one with `openssl rand -hex 32` (64 hexadecimal characters). See [Ping authentication](signals.md#ping-authentication). A personal token cannot read group secret metadata unless its owner is a group member or manager. Group tokens may read metadata in their own group. Group tokens cannot manage global receivers or secrets, and external environment/file bindings remain instance-admin operations.

Token management, credential revelation, user-account mutations, membership changes and signal transfers remain browser-only. Instance read/write tokens can manage groups, group resources and global resources, but cannot grant roles or create additional API tokens. Treat read/write tokens as trusted credentials: receiver editors can configure arbitrary destinations and therefore can use any secret available in their scope.

## Routes

The paths below are relative to `/api/v1`. Include any deployment route prefix before `/api/v1`. The `group` and `id` parameters use the identifiers returned by the API; secret endpoints use the immutable secret name.

| Resource                                            | Methods          |
| --------------------------------------------------- | ---------------- |
| `/groups`                                           | GET              |
| `/groups/{group}`                                   | GET              |
| `/groups/{group}/signals`                           | GET, POST        |
| `/groups/{group}/signals/{id}`                      | GET, PUT, DELETE |
| `/groups/{group}/signals/{id}/receivers/{receiver}` | PUT              |
| `/groups/{group}/signals/{id}/history`              | GET              |
| `/groups/{group}/history`                           | GET              |
| `/groups/{group}/receivers`                         | GET, POST        |
| `/groups/{group}/receivers/{id}`                    | GET, PUT, DELETE |
| `/groups/{group}/secrets`                           | GET, POST        |
| `/groups/{group}/secrets/{name}`                    | GET, PUT, DELETE |
| `/admin/groups`                                     | GET, POST        |
| `/admin/groups/{group}`                             | PUT, DELETE      |
| `/admin/receivers`                                  | GET, POST        |
| `/admin/receivers/{id}`                             | GET, PUT, DELETE |
| `/admin/secrets`                                    | GET, POST        |
| `/admin/secrets/{name}`                             | GET, PUT, DELETE |
| `/admin/users`                                      | GET              |

## Mute an assigned receiver

A signal's `receiver_ids` contains all assignments, while `disabled_receiver_ids` contains only muted assignments. Both fields can be supplied when creating or fully replacing a signal. Omission of `disabled_receiver_ids` on replacement enables every assigned receiver. To change one assignment without replacing the signal, use the idempotent endpoint:

```sh
curl -fsS -X PUT "$BASE/api/v1/groups/$GROUP_ID/signals/$SIGNAL_ID/receivers/$RECEIVER_ID" \
  -H "Authorization: Bearer $ECHO_API_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"enabled":false}'
```

`enabled` must be explicitly supplied. The operation requires group member write access and an existing assignment. It returns 204; an unknown signal or unassigned receiver returns 404. Send `true` to resume future notifications. See [Signals](signals.md#temporarily-mute-notifications) for cancellation semantics.

## Create a webhook receiver

```sh
curl -fsS "https://echo.example.com/api/v1/groups/$GROUP_ID/receivers" \
  -H "Authorization: Bearer $ECHO_API_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"name":"Operations","kind":"webhook","settings":{"url":"https://notifications.example.com/webhook","method":"POST","headers":{"Content-Type":"application/json"}}}'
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

The optional `preset_metadata` object in receiver settings stores the copied editor schema (`name`, `description`, and `vars` definitions). It is write-only, like the other receiver settings. API clients can supply it when creating or replacing a receiver; the `preset` ID alone does not apply preset defaults. All `vars` values remain strings. See [Notification templates](notification-templates.md) for supported metadata fields. The old `subject` field is no longer accepted. Preview and test remain browser-only actions. See [Notification templates](notification-templates.md) and [Receivers](receivers.md).

## Responses

Successful GET requests return JSON. Creation returns HTTP 201 and the created identifier. Updates return 200 or 204, depending on the resource. Deletion returns 204. Errors from registered API handlers use JSON problem responses. Unknown routes and unsupported HTTP methods use the standard Go HTTP plain-text 404 and 405 responses; 405 responses include the `Allow` header. Missing, invalid, revoked or expired credentials return 401; insufficient permissions return 403. Invalid input returns 400; unknown resources return 404.

See the OpenAPI specification for the complete schema and operation-specific responses. Do not send API tokens to `/ping` or signal tokens to `/api/v1`.

### Receiver icons

Receiver definitions accept a catalog identifier in `icon` (empty selects the default). To create or replace a custom image, send `"icon": "custom"` together with `"icon_data"` containing base64-encoded SVG, PNG or JPEG bytes. SVG input is structurally validated, not sanitized, and limited to 256 KiB; raster input is limited to 1 MiB; the receiver JSON request body is limited to 2 MiB. Sending `icon: custom` without image bytes retains an existing custom image; choosing a non-custom icon removes it. Receiver responses contain the identifier but never the image bytes. WebP uploads through the browser are converted to PNG before submission.
