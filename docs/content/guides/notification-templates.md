# Notification templates

Every receiver has a title template and a body template. The rendered title becomes the subject for email and is available as `.Title` in webhook and email bodies. Both use Go templates and the `containeroo/tmplfuncs` helper set, including `json`, `default` and the `formatDuration` alias for `duration`.

## Configure a receiver

Open **Notification configuration**, choose a preset and click **Apply preset**. This copies its title, body, variable defaults, logo (if specified) and connection defaults into the editor. Applying a webhook preset replaces the header rows and response rule; review the destination and re-add required authorization headers. Save the receiver to persist the copied configuration. Existing receivers do not change when a preset file changes. Declarative receivers can inherit presets at provisioning time; see [Declarative resource configuration](../administration/resource-configuration.md#preset-inheritance-and-overrides) for override and revision rules. Preset-defined fields use their declared labels and control types; change their values without renaming their keys. Add arbitrary key/value pairs under **Custom variables**. The preset selector is above the fields it populates, including Response validation. Browsing presets does not change settings until you confirm Apply preset.

The built-in presets are Generic webhook, Slack Bot, Slack Incoming Webhook, Discord, Microsoft Teams (workflow accepting Adaptive Cards), ntfy, Gotify and Email. The provider-specific presets are examples, not special receiver types. Configure the actual endpoint and required credentials for your service.

For Slack Bot, set `channel` to the destination channel ID, and add `Authorization: Bearer ${slack-token}` with a secret in the receiver's scope. The preset targets `https://slack.com/api/chat.postMessage`, and requires a JSON boolean `true` at `/ok` even when HTTP returns 200. Slack Incoming Webhook instead uses a channel-bound URL and expects HTTP 200 with the text `ok`. Both Slack presets use a clickable signal title, colored attachment, reason or downtime, description, labels and scheduling fields. Optional metadata is omitted when unavailable. Both presets use native attachment title links and plain-text fields, with no provider-specific Go template functions. Long label lists are bounded in the templates. The default title prefix is empty. Existing receivers keep their saved templates. Reapplying a preset replaces connection defaults and headers, so preserve or re-add authorization and verify the destination before saving. See [Upgrading](../administration/upgrading.md#notification-template-compatibility) for older preset formats.

Open **Preview** to render the selected event without sending a notification. Changing the event or **Show test formatting** updates the preview immediately. Editing a template or variable refreshes it after you pause typing for half a second. Test formatting sets `.Test` to true and adds the `[TEST]` title prefix. The Slack presets also change the accent color.

![Slack Bot notification preview rendered without sending a notification](/assets/screenshots/notification-preview.png)

## Variables and rendering

Variables are strings, stored with the encrypted receiver settings. They are available in both templates as `.Vars.channel` or `index .Vars "channel"`. Missing map keys evaluate to the empty string. Signal labels are separate from receiver variables: use `.Labels.environment` or `index .Labels "service.name"`. Preview and receiver tests use representative sample signal metadata. Use `default` to supply a fallback. Variable values support the same `${name}` references as connection settings, including multiple references and literal prefixes. Store credentials as scoped secrets instead of literal variables. Echo resolves references once per delivery or receiver test, including retries; previews use harmless sample values. Secret-backed preset variables must satisfy their required and typed constraints after expansion.

For example, set `channel` to `${slack-channel}` and use `{{ .Vars.channel | json }}` in a JSON webhook template. The resolved value is passed to the destination only through the rendered notification; check your templates before using confidential variables, because some presets display custom variables. Template source itself does not interpolate `${name}`. Text and custom variable editors support the secret picker; other preset controls offer **Use secret reference**.

| Field                                              | Meaning                                                                                                                         |
| -------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| `.SignalTitle`                                     | Original signal title                                                                                                           |
| `.Description`                                     | Current signal description                                                                                                      |
| `.Labels`                                          | Current signal key/value labels                                                                                                 |
| `.Title`                                           | Rendered title in the body; original signal title while rendering the title template                                            |
| `.Status`, `.Kind`                                 | `missing`, `restored`, `runtime_warning`, `runtime_degraded`, `runtime_recovered`, `metric_failed` or `metric_recovered`        |
| `.EventLabel`                                      | Default human-readable event label                                                                                              |
| `.Test`                                            | Boolean indicating a simulated event                                                                                            |
| `.Vars`                                            | Receiver-specific string variables                                                                                              |
| `.GroupName`, `.SignalID`                          | Owning group and signal identifier                                                                                              |
| `.At`, `.Timestamp`                                | Original event time                                                                                                             |
| `.GroupID`, `.SignalURL`                           | Current owning group ID and authenticated browser overview URL (not a ping URL; absent for actual test sends)                   |
| `.Reason`                                          | Recorded lifecycle reason, when available                                                                                       |
| `.ExecutionSummary`                                | Optional short success summary snapshotted with a restored notification; empty for other events.                                |
| `.FailureMessage`                                  | Optional short diagnostic snapshotted with a failed report that caused this notification; empty for other events.               |
| `.OutageStart`, `.Downtime`                        | Outage start (`*time.Time`, possibly nil) and restored outage duration (`time.Duration`); check `.OutageStart` before rendering |
| `.LateAfter`, `.Cron`, `.Timezone`, `.GracePeriod` | Event-time interval, cron expression, IANA timezone and grace period                                                            |
| `.LastPing`, `.NextExpected`                       | Event-time last successful ping and expected deadline (`*time.Time`, possibly nil)                                              |
| `.Since`                                           | Elapsed time between the last successful ping at or before the event and the event itself; not downtime                         |

New notification events snapshot schedule and ping timestamps when recorded; retries retain that context. Title, description, labels and group are still read at delivery time. Preview links use example data; real test sends omit links to nonexistent signals. For optional timestamps use `{{if .LastPing}}{{.LastPing.UTC.Format "2006-01-02 15:04:05 UTC"}}{{end}}`.

For example, a title template can customize its label:

```gotemplate
{{- $label := .EventLabel -}}
{{- if eq .Status "missing" -}}
  {{- $label = .Vars.status_label_missing | default "Missing" -}}
{{- else if eq .Status "restored" -}}
  {{- $label = .Vars.status_label_restored | default "Signal restored" -}}
{{- end -}}
{{- .SignalTitle }}: {{ $label -}}
```

The body receives the result:

```gotemplate
{"text": {{ .Title | json }}, "test": {{ .Test | json }}}
```

Echo prefixes the rendered title with `[TEST]` for simulated events unless it already has that prefix. Use the **Preview** controls to render unsaved title, body and variables against representative Missing, Restored, Slow execution, Runtime degraded or Runtime recovered data, optionally with `.Test` enabled. Preview substitutes sample values for secret references and never reads credentials or contacts the receiver. The Test action sends using saved settings; see [Receivers](receiver.md).

To include a diagnostic in a JSON webhook body, explicitly escape it with the JSON helper:

```gotemplate
{"text": {{ .Title | json }}{{if .FailureMessage}}, "failure_message": {{ .FailureMessage | json }}{{end}}}
```

For email bodies, use `{{if .FailureMessage}}Diagnostic: {{.FailureMessage}}{{end}}`. Avoid inserting caller-controlled messages into email subjects or HTTP headers. The Missing preview provides example diagnostic text; real test sends and ordinary deadline alerts have no script diagnostic. Existing saved templates are not rewritten.

## Custom presets

Use `--template-directories` to load one or more deployment directories:

```sh
./echo --template-directories ./team-templates --template-directories ./site-templates
```

Each directory has `webhook/` and/or `email/` subdirectories. A preset is a complete directory:

```text copy=false
webhook/slack-bot/
  preset.yaml
  title.tmpl
  body.tmpl
```

The directory name is its ID; later directories replace the entire preset with the same kind and ID. YAML must contain one document with known fields, and both templates are required. Restart Echo to reload the catalog. The preset ID and a copy of its variable definitions are saved with the encrypted receiver settings. The editor uses that snapshot even if the installed preset is changed or removed. Older receivers without a snapshot can use the current preset definitions on their next edit; their saved variable values are retained. Delivery uses the saved title, body, variables and connection settings, not the preset files.

Example `preset.yaml`:

```yaml
name: Slack Bot
description: Post to Slack using a bot token.
icon: slack
webhook:
  url: https://slack.com/api/chat.postMessage
  method: POST
  headers:
    Content-Type: application/json
  response:
    json:
      pointer: /ok
      equals: true
      error-pointer: /error
vars:
  channel:
    label: Channel
    description: Destination channel ID.
    type: text
    required: true
    order: 10
    default: ""
  status_label_missing:
    label: Missing label
    order: 20
    default: Missing
  status_color_missing:
    label: Missing color
    type: color
    order: 30
    default: "#A30200"
  format:
    label: Message format
    type: select
    order: 40
    default: short
    options:
      - value: short
        label: Short
      - value: detailed
        label: Detailed
```

### Variable presentation

| YAML property | Meaning                                                                             |
| ------------- | ----------------------------------------------------------------------------------- |
| `label`       | Visible form label; falls back to the variable key                                  |
| `description` | Optional help text                                                                  |
| `type`        | `text` (default), `color`, `textarea`, `select`, `boolean`, or `number`             |
| `default`     | String copied when applying the preset                                              |
| `required`    | Require a nonempty value before saving                                              |
| `placeholder` | Optional input hint                                                                 |
| `order`       | Positive display order; unspecified/zero fields follow in alphabetical order        |
| `options`     | For `select` only: a list of unique, nonempty `value` strings with optional `label` |

All `.Vars` values remain strings. Colors accept `#RRGGBB`; numbers accept finite decimal or exponent notation; boolean checkboxes submit `"true"` or `"false"` (false is a valid required value). A required field may have an empty default so that the editor prompts for the value. Presets must have valid definitions and defaults. The server validates values against the copied schema on save. Choose **Apply preset** again to replace the copied definitions and defaults explicitly. Custom variables cannot duplicate a predefined key.

For email presets, use `email:` instead of `webhook:` with optional `host`, `port`, `tls`, `from` and `to` defaults. Do not put literal credentials in preset files. The picker exposes its metadata to authorized receiver editors.

### Runtime warning events

A signal with an enabled runtime warning threshold sends a `runtime_warning` event to its enabled assigned receivers that accept Missing notifications. `.EventLabel` is `Slow execution`, `.Reason` describes the exceeded threshold, and `.OutageStart` is unset. Runtime warnings do not represent an outage or restoration. Use the Slow execution preview and test controls to check any custom template that assumes there are only two notification statuses. Existing templates are not rewritten.

Metric alerts use the receiver's Missing preference for `metric_failed` and Restored preference for `metric_recovered`. Include `{{ .Reason }}` in a custom template to show the metric name, reported value and expected comparison.

Automatic runtime degradation detection emits `runtime_degraded` and `runtime_recovered` separately from Missing and Restored. The event label and reason describe the measured runtime and comparison baseline; outage fields remain unset. Degradation follows Missing receiver preferences and runtime recovery follows Restored preferences. Both event kinds are available in Preview and Test; custom templates should handle them explicitly. Existing saved templates are not rewritten.
