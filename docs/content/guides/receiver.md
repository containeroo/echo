# Receivers

Receivers deliver notifications when a signal becomes Missing or is restored. A receiver is either a Webhook or Email receiver. Services such as Slack and Discord are webhook destinations, not separate receiver types.

![Group receivers with notification types and actions](/assets/screenshots/receivers.png)

Select a receiver name to open its detail page. **Overview** shows the receiver type, notification preferences and latest delivery update. **Signals** lists current assignments, including muted ones. **Activity** shows delivery outcomes, errors and retry attempts. Open a signal from a delivery to investigate its activity.

![Slack receiver overview and notification configuration](/assets/screenshots/receiver-overview.png)

Group pages show only that group’s signals and deliveries, including those sent through global receivers. Administrators can open a global receiver under **Administration** to see activity across groups.

## Ownership

Create group receivers inside a group. Instance administrators can create global receivers under Administration. Groups can assign global receivers but cannot view or modify their delivery settings or credentials. See [Groups and permissions](groups.md).

![Global receivers managed by an instance administrator](/assets/screenshots/global-receivers.png)

## Webhook

Choose Webhook and configure a name, destination URL, HTTP method, optional headers, title and body templates. POST is the default; GET, PUT, PATCH and DELETE are also supported. Configure the final URL because redirects are not followed. All outgoing webhook requests, including receiver tests and retries, send `User-Agent: echo/<version>` (for example `echo/v0.1.0` or `echo/dev`). Echo manages `User-Agent`, `Idempotency-Key`, `X-Echo-Test`, `X-Echo-Timestamp` and `X-Echo-Signature`; these names cannot be configured as custom headers, regardless of casing. Email notifications carry the same build identity in `X-Mailer`.

For example, set `Content-Type` to `application/json` and use `Authorization: Bearer ${slack-token}` when the target requires a bearer credential. Create the named [secret](secrets.md) in the same scope first. Literal header values remain supported. Create a missing secret directly from the field’s secret picker; Echo inserts the reference and keeps the receiver editor open. Closing a changed receiver editor (including a click outside the dialog or Escape) asks whether to keep editing, discard changes, or save and leave. Browser refresh and tab closure use the browser’s native unsaved-changes warning.

![Webhook receiver configuration with the saved Slack receiver](/assets/screenshots/receiver-configuration.png)

## Email

Configure the SMTP host, port, sender, recipients and optional username/password. Email defaults to STARTTLS. The title (email subject) and body are Go templates. Select a TLS mode appropriate for the SMTP server; avoid sending credentials over unencrypted transport.

## Notification events and appearance

Receivers notify on both Missing and Signal restored by default. Use Notify on to choose Missing only, Restored only, or both. Missing includes runtime warnings and degradation alerts; Restored includes runtime recovery alerts. New transitions respect these settings; existing queued deliveries are not changed. History is unaffected.

Choose an optional icon from the embedded catalog, additional administrator-installed icons, or upload an image in the receiver editor. Icons are cosmetic and appear wherever the receiver is shown; they do not change delivery behaviour or payloads. Signals themselves have no icons.

Use **Change** beside the receiver name to choose an icon or upload a custom image. The image is stored with that receiver when you save. To replace it, upload another image; to remove it, select a catalog icon or Default and save. Deleting the receiver deletes its uploaded image. A global receiver uses the same image in every group that references it. There is no separate icon management page.

Uploads accept SVG (up to 256 KiB), PNG, JPEG and WebP (up to 1 MiB). Raster images must be at most 2048 × 2048 pixels and are stored as PNG with their longest edge limited to 128 pixels. The browser converts WebP to PNG before submitting it. SVGs retain their original bytes and must be well-formed XML with one SVG root in the SVG namespace. DTDs and processing instructions other than the initial XML declaration are rejected. SVGs are limited to 512 elements and 24 levels of nesting. Echo does not sanitize drawing instructions, styles or active content. Icons and previews are displayed only as images; SVG responses use restrictive sandboxed Content Security Policy and attachment disposition to prevent direct document rendering. Complex artwork may still consume significant browser resources. Only open downloaded SVG files from trusted sources. Transparency is preserved; no white background is applied by Echo.

Administrators can add catalog SVGs using `--icon-directory` (see [Configuration](../administration/configuration.md)). Administrator-provided catalog artwork uses the same validation rules as receiver uploads. Embedded artwork remains trusted. All replicas must use the same directory contents. Uploaded images are held in PostgreSQL and can be read only by authenticated accounts with access to the receiver. If a catalog icon is removed, its display falls back to the receiver kind; select an available icon before saving the receiver again.

## Test a receiver

Use **Test** beside a saved receiver or in its edit dialog to send one notification immediately. It uses the saved destination, templates, secret references and signing key, including the configured HTTP method or SMTP settings. Group members and managers can test receivers in their group; only instance administrators can test global receivers.

Choose Missing, Signal restored, Slow execution, Runtime degraded or Runtime recovered in the Test dialog. Tests always use saved settings; save edits first to test the new configuration. Test notifications carry the corresponding actual event status and `.Test = true`, a `[TEST]` rendered title/email subject, and `X-Echo-Test: true` on webhook requests. A custom webhook body may omit the title; the header still distinguishes tests. The test ignores notification preferences, does not change signal state or history, and does not enqueue or retry deliveries. The result reflects configured response acceptance, not whether a person received or read the notification. A failed or interrupted request may still have reached its destination.

## Response validation

By default, any HTTP 2xx response succeeds. Expand **Response validation** to override accepted status codes and optionally require a text or typed JSON body match. Text can match the entire body or a substring. JSON uses RFC 6901 pointers and exact typed equality; `true` and `"true"` are different. An empty pointer selects the root value. Both the status and body rule must pass. For example:

```yaml
response:
  json:
    pointer: /ok
    equals: true
    error-pointer: /error
```

Echo uses NotifyKit's response validator. A manual test displays a dismissible notification with the result, HTTP status when available, and a validation failure reason. If a JSON error pointer is configured, Echo may also display a short identifier-like error code (for example `channel_not_found`). Free-form text and known connection and template variable values are suppressed; select an error pointer that contains only non-sensitive diagnostics. Manual receiver tests log their start and successful completion at DEBUG level and failures at WARN level, including elapsed time, HTTP status when available and the same optional sanitized error code displayed in the UI. Raw response bodies, connection credentials and unfiltered errors are never logged. Normal failed deliveries follow the configured retry schedule. The preview renders an ordinary Missing or Restored example without sending a notification; actual test deliveries retain their `[TEST]` title and test header.

## Delivery and security

Full receiver settings are encrypted in PostgreSQL with AES-256-GCM. Authorized editors can view literal header values. Keep receiver editors trusted: they can configure arbitrary network destinations and use secrets in their scope. Restrict network egress as appropriate.

Failed notifications use capped exponential backoff (three total attempts by default). History retains the delivery result and completed attempts; exhausted deliveries can be explicitly retried by a manager or administrator. Delivery may be repeated after an interruption or failed acknowledgement; use the `Idempotency-Key` header to deduplicate webhook retries. Receiver edits apply to future claims; a send already claimed may use the previous settings. See [History and availability](history.md) for delivery attempts and [Operations](../administration/operations.md) for retry configuration.

## Webhook signing

Webhook signing is optional and disabled by default. Choose **Add signing key** in the webhook editor to generate a random HMAC-SHA256 key or supply a custom high-entropy key. Each enabled receiver has its own key, encrypted with its receiver settings. Authorized receiver editors can reveal or copy the current key, keep it, generate a replacement, or choose **Remove signing key** to disable signing on save. Email receivers do not use webhook signing. Generated keys contain 32 random bytes encoded as 43 unpadded Base64url characters. Custom keys must contain 32–256 ASCII characters (letters, digits, `-` and `_`); `openssl rand -hex 32` produces a suitable 64-character key. The same requirement applies to the resolved value when using secret references. Do not reuse custom signing keys between receivers. Webhook redirects are not followed; configure the final destination URL.

For signed webhook deliveries Echo adds `X-Echo-Timestamp` (Unix seconds) and `X-Echo-Signature` (`sha256=` followed by lowercase hexadecimal). The signing key is used as its literal UTF-8 string, not base64-decoded. The HMAC message is the following exact byte sequence, with LF delimiters and no extra trailing newline beyond the actual body:

```text copy=false
<timestamp>\n<HTTP method>\n<escaped request path and query>\n<raw HTTP body>
```

Verify against the original request target and unmodified body using constant-time comparison. Reject stale or excessively future timestamps (for example, outside a five-minute window) and deduplicate using `Idempotency-Key` to limit replay and retry effects. Timestamp freshness alone does not prevent replay inside that window. Rotate destination keys in coordination with Echo. Existing queued deliveries use the receiver's current signing configuration at send time. Unsigned deliveries omit both signature headers; idempotency keys and redirect restrictions still apply.

See [Notification templates](notification-templates.md) for customizing payloads.
