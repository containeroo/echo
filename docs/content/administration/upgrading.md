# Upgrading

## Before upgrading

- Review the release notes and pin the target image version.
- The default ping history limit is 1,000 ordinary ping events per signal. Set `ECHO__PING_HISTORY_LIMIT=0` before starting the new version to disable this count limit; age-based retention remains active.
- Back up PostgreSQL, the receiver encryption key and deployment credentials; test restoration.
- Review schema compatibility before starting the new version. Do not assume an older binary can read a migrated database.

## Database migrations

Back up PostgreSQL and the original encryption key separately. Store deployment credentials securely. Test restoring both together before relying on the backup. Echo applies its PostgreSQL migrations at startup. New installations use `001_baseline.sql` followed by `002_receiver_enabled.sql` and `003_receiver_icons.sql`. Existing baseline databases gain the assignment mute state automatically; all existing assignments remain enabled. Stop old replicas before upgrading to the receiver-muting release, because older binaries do not honor the mute state.

Databases created with the earlier development migrations (`001_initial.sql` through `009_notification_context.sql`) are not automatically upgraded to this baseline. Echo rejects the old migration history at startup. Use a fresh database for disposable development data, or plan and validate a manual migration if existing data must be retained. Never delete a populated production database or edit its migration records simply to bypass this check. Back up and review migration changes before deploying a new release.

### Native signal UUIDs

Migration `023_native_signal_ids.sql` changes `signals.id`, `signal_state.id` and the signal foreign keys in events, executions, pauses and receiver assignments from text to native PostgreSQL UUIDs. Existing canonical lowercase UUID strings, public ping URLs, aliases, browser slugs and history are preserved. Noncanonical identifiers are rejected rather than normalized or silently reassigned. The migration rebuilds affected relations and indexes inside the migration transaction; stop every old Echo process and allow sufficient free database and WAL space before applying it. The bounded ping retention scan restarts from the beginning; counters and retention schedules remain unchanged. Group, receiver, secret and API token identifiers retain their existing types. A fresh development database is also supported.

### Adaptive ping retention

Migration `022_adaptive_ping_retention.sql` adds a separate persisted count-retention deadline and backoff interval. It does not delete or rewrite signal history. On startup the enabled count-retention schedule is initialized within one minute; subsequent restarts preserve its saved deadline. Stop older maintenance replicas before upgrading, since they do not honor the independent schedule.

### Lazy scheduler checks

Migration `021_lazy_schedule_checks.sql` adds and backfills `signal_state.next_check_at`, replaces the exact schedule deadline index, and sets the runtime heap fillfactor to 80. Existing exact deadlines, signal states, execution limits and history are preserved. The scheduler consumes conservative checks and always evaluates the actual failure deadline before recording an outage. Stop older replicas before upgrading; the migration performs a runtime-table update and index rebuild atomically and requires sufficient disk space. The fillfactor applies to new page allocation and does not rewrite existing pages by itself.

### Signal configuration and runtime state

Migration `020_signal_state.sql` moves mutable monitoring state into a one-to-one `signal_state` table. It copies existing timestamps, outage and pause state before installing triggers, preserves signal identifiers and history, then drops the moved columns from `signals`. Stop all old Echo processes before running this migration; older binaries cannot use the new schema. The migration runs atomically and requires sufficient space for the copied state and new indexes. No application compatibility view or duplicate runtime-state writes are maintained. The schedule interval and grace period remain authoritative in `signals`; a database trigger maintains their derived inputs for the generated runtime deadline. For disposable development databases, initializing a fresh database also works.

### Ordinary ping history and cooperative maintenance

Migration `018_cooperative_maintenance.sql` adds only maintenance request, scan progress, availability boundary and cumulative pruning metadata. It does not rewrite or delete existing history. Stop all old replicas before starting the new version: old binaries still write duplicate execution rows and perform synchronous maintenance, and do not honor the new global availability boundary. No database reset is required. New ordinary unkeyed pings and failures without a matching execution or numeric exit code record activity only; explicit starts, correlated reports and numeric exit codes still retain execution records. Historical duplicate execution rows remain readable until normal age-based retention removes them. Execution totals therefore change gradually during the transition. The default maintenance interval changes from 24h to 1m unless explicitly configured; manual requests are now asynchronous. Ensure at least one maintenance-role process is running and PostgreSQL autovacuum is enabled.

### History indexes and retention

Migration `017_history_indexes.sql` replaces the full execution correlation uniqueness constraint with a partial unique index on non-null run IDs and removes the superseded runtime deadline index. No history rows are removed or rewritten. Existing run IDs remain unique within their signal. The replacement index is built inside the migration transaction; stop older replicas and allow a maintenance window and sufficient free disk space for large execution history tables. Housekeeping now commits smaller batches instead of one large pruning transaction; configured retention periods and history semantics are unchanged.

### Selective scheduler wakeups

Migration `016_selective_scheduler_wakeups.sql` replaces the schedule notification triggers. It does not rewrite tables or change persisted schedules, runs or delivery state. Ordinary postponed deadlines no longer wake the scheduler; existing timers safely reread the database when they fire. All replicas should use the same version.

### Indexed scheduler deadlines

Migration `015_schedule_deadlines.sql` adds a stored generated deadline and a partial index to `signals`. Existing schedules and history are preserved; PostgreSQL calculates the new value from existing timestamps, cadence and grace period. The migration rewrites the signals table and builds the index under the existing migration transaction, so schedule a maintenance window and allow sufficient free disk space for large databases. Back up PostgreSQL before upgrading.

### Persistent notification delivery leases

Migration `013_delivery_leases.sql` adds nullable lease fields and an ordering index to the notification queue. Existing pending deliveries, attempt history, retry budgets and idempotency keys are preserved. Stop all old replicas before starting the new version: older workers do not honor persistent leases and could repeat or reorder sends. Do not mix old and new workers during a rolling upgrade. No database reset is required.

### Runtime warnings and execution stalls

Migration `010_execution_health.sql` adds runtime warning, heartbeat and progress settings and timestamps. Existing signals and running executions retain disabled new limits; previously configured maximum runtime remains intact. Ordinary ping URLs remain supported when the new limits are disabled. Stop old replicas before upgrading because they do not enforce the new deadlines. Back up PostgreSQL first; start only replicas running the new version after migration. Review custom receiver templates before enabling runtime warnings.

### Optional failure messages

Migration `009_failure_messages.sql` adds opt-in diagnostic storage. Existing signals default to disabled; existing receiver templates and execution history are unchanged. Failure POST bodies are limited to 2048 bytes of valid plain text. Older replicas ignore these bodies, so deploy the same version on all replicas.

### Pause and resume

Migration `008_signal_pauses.sql` adds durable pause state and excluded monitoring intervals. Existing signals are not paused automatically. Stop old replicas before upgrading; they do not respect pause state or timed resumption. Keep the history and database backups as usual.

### Execution monitoring

Migration `007_execution_monitoring.sql` adds execution tracking and independent maximum runtime settings. Existing signal IDs, ping aliases, schedules and receiver assignments are preserved. Runtime limits default to disabled and existing jobs continue to use their original ping endpoints. Execution history begins after the migration; existing historical events are not backfilled. Stop older replicas during rollout to prevent them bypassing the new execution lifecycle. Back up the database before applying the migration.

### Signal and receiver browser URLs

Migration `006_resource_slugs.sql` assigns scope-local readable identifiers to existing signals and receivers without changing their UUIDs or ping aliases. Browser detail and editor links require canonical slugs. Stop older application replicas before upgrading because old binaries cannot insert records with the new required slug columns. Existing data and ping clients need no changes. New browser-created signals suggest a custom ping alias by default.

### Group URL slugs

Migration `005_group_slugs.sql` assigns unique readable slugs to existing groups without changing group UUIDs or relationships. Browser UUID links remain valid. Stop older replicas before upgrading: older binaries cannot create groups after the new required slug column is added. Start all replicas with the new version. No data reset is needed. See [Groups and permissions](../guides/groups.md#group-urls).

## Receiver encryption key format

Echo now accepts exactly 32 literal bytes for `ECHO__RECEIVER_ENCRYPTION_KEY`, rather than decoding Base64. Existing 44-character encoded keys are rejected at flag parsing. Do not truncate an old key or replace it with a new one while retaining its database: the database key verifier and existing encrypted receiver settings and secrets require the original key material.

For an existing database, keep the previous version and its key until you have planned and tested a key migration. The original decoded bytes would have to be preserved; arbitrary binary keys may not be representable in environment variables. No automatic re-encryption or key rotation is provided. For a disposable development database, back up anything needed and initialize a fresh database with a newly generated 32-byte key. The same restriction applies to `.dev-receiver-key` used by `make run`.

## Docker Compose volumes

The `echo-db` named volume preserves the original development volume name within the same Compose project. If you already deployed the earlier example with a `postgres-data` volume, keep that stack configuration until you have backed up and migrated its data; switching to the new volume name without migration would initialize an empty database.

## Notification template compatibility

The previous flat `.tmpl` / `.subject.tmpl` layout is no longer used. Convert custom presets to the directory layout and replace old `.Subject` references with `.Title` in body templates and `.SignalTitle` for the original signal name. Existing encrypted receiver bodies are not rewritten; reapply presets or edit and save existing configurations. The old `subject` settings field is replaced by `title`.

Receivers saved using temporary development-only provider-specific template functions must be updated before sending or previewing; those functions are no longer registered. Reapply the desired preset or edit and save its templates. Remove any previously saved custom values for managed webhook headers (`User-Agent`, `Idempotency-Key`, `X-Echo-Test`, `X-Echo-Timestamp`, `X-Echo-Signature`) before saving again. Delivery ignores legacy values.

### Successful execution summaries

Migration `011_execution_summaries.sql` adds independently opt-in success summary storage. Existing signals default to disabled, and retained failure messages are unaffected. Explicit `/0` POST reports accept up to 2048 bytes of plain text; ordinary ping bodies remain ignored. Upgrade all replicas together.

## Declarative resource schema

Deployments using `ECHO__CONFIG_DIRECTORY` must update their resource documents to the [declarative resource schema](resource-configuration.md) before starting the new version. Use the `metadata` envelope, `spec.title`, `spec.type` for receivers and the separate preset, settings, templates and vars fields. Remove the directory-wide `Configuration` manifest. Migration `014_resource_revisions.sql` replaces the global revision with optional per-resource revisions; existing managed resources begin unversioned and retain their identities and fingerprints. No re-adoption is required. Set `metadata.revision` on any resource that needs stale-write protection. Upgrade all replicas together and apply the same desired resources and preset catalog.

## Development compatibility removal

Browser group, signal and receiver editor navigation requires canonical slugs. The former `/signals/configure` route, UUID redirects, `?edit=` and implicit monitoring tabs have been removed. Use explicit `?tab=activity` or `?tab=executions` for filtered signal detail views. API UUID identifiers, permanent ping URLs and ping aliases remain supported. Notification deliveries now require the original event schedule snapshot; migration `019_require_notification_snapshots.sql` refuses a database with obsolete pending or exhausted notification snapshots. Recreate a disposable development database if that check fails. The migration does not delete data. Existing historical migration files are unchanged.
