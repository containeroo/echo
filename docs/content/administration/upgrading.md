# Upgrading

The application listener no longer accepts reports. Route the `/ping` subtree under any configured route prefix to the ingestion listener (default port 8082), or update clients to use the new address. Generated ping links inherit `ECHO__PUBLIC_URL`. Set `ECHO__INGESTION_PUBLIC_URL` on server replicas when reports use a different host or port.

## Upgrading to baseline 17

Back up PostgreSQL and the receiver encryption key, then stop all Echo processes. Check the database revision before starting the new version.

```sql
SELECT max(version) FROM echo_schema_migrations;
```

- **Revision 15** (Echo v0.34.1) requires an intermediate upgrade. Start one v0.36.1 instance with the same database and encryption key. Wait for revision 16, then stop that instance.
- **Revision 16** can upgrade directly. Start one new instance and confirm that it records revision 17 before starting the remaining replicas.
- **Earlier revisions** require a release containing the missing migrations. Check the migration notes below before upgrading.

If the upgrade fails, keep other replicas stopped. Check the recorded revision and resolve the migration error before retrying. To roll back across the baseline, restore the backup before restarting the previous release.

## Legacy development databases

Development schemas that predate `001_fresh_baseline.sql` have no automatic upgrade path. Keep the old database and its encryption key until you have verified the replacement. For a disposable installation, start Echo with a new empty database. All replicas sharing a database must run the same version and use the same receiver encryption key.

Reinitializing a database removes its users, configuration, receivers, signals and history. Back up any existing data and the receiver encryption key before replacing a database. Reapply your desired configuration and create the initial administrator in the new database.

## Batching defaults

Ordinary ping batching is enabled by default (64 pings, 2ms maximum collection delay, two workers and a 4096-request queue). Set `ECHO__INGESTION_BATCH_SIZE=0` to retain synchronous ingestion. The default scheduler transaction limit is now 256 distinct signals; set `ECHO__SCHEDULER_BATCH_SIZE=100` to retain the previous limit. Explicit environment variables or flags continue to override the defaults. These settings do not themselves require a database migration. See [Configuration](configuration.md) for details.

## Receiver encryption key format

Echo reads exactly 32 literal bytes from `ECHO__RECEIVER_ENCRYPTION_KEY`. Older releases decoded Base64. If your installation uses an encoded key, keep the previous release and key until you have tested a migration that preserves the original decoded bytes. Truncating the encoded value or generating a replacement key prevents Echo from reading existing secrets. Echo does not automatically re-encrypt them.

## Notification template compatibility

Existing receivers keep their saved templates. Convert older flat `.tmpl` and `.subject.tmpl` files to the [current preset layout](../guides/notification-templates.md). In body templates, replace `.Subject` with `.Title` for the notification title or `.SignalTitle` for the signal name. Preview the result before saving. If you reapply a preset, check the destination and authorization headers.

## Consolidated migrations

A consolidated baseline replaces all migrations through the revision recorded in its `echo:replaces-through` header. Empty databases execute the baseline. Existing databases at the replaced revision adopt the baseline without executing its SQL. Older databases must first upgrade using a release that includes the missing migrations. Back up PostgreSQL before upgrading; downgrading across a baseline is not supported.

Maintainers can run `make baseline-merge` to generate a candidate in `build/baseline`, then `make baseline-cleanup` to revalidate and install it. Both commands use disposable PostgreSQL containers.

## Historical migrations

These notes apply when an intermediate release runs the original migrations. A fresh installation starts with the consolidated schema.

### Runtime degradation detection

Migration 004 adds opt-in runtime monitoring. Existing signals keep detection disabled. Allow time for PostgreSQL to index measured runs and validate the event constraint. Migration 005 preserves execution history and detector state while adding a reset cutoff and a reset event that sends no notifications.

### Count-based history migration

Back up PostgreSQL and stop older maintenance workers before applying migration 019. It adds a queue, history triggers and availability storage. Creating triggers takes table locks. Older workers still delete records by age. Remove `--history-retention`, `--notification-retention`, `--maintenance-interval` and their environment equivalents. Replace any zero limits with positive values unless you deliberately enable `--allow-unlimited-history`.

Migration 0020 expands every 1,000-ping ring at revision 0 to 2,000 at revision 1, including explicitly configured limits. Remove the old limit and revision settings before startup. To return to 1,000, set `--ping-history-limit=1000` and `--ping-history-revision=2` after upgrading. The migration preserves existing pings and blocks ping writes until it commits. Schedule it during low traffic. If it fails, PostgreSQL rolls back the resize. Correct the cause and restart Echo. Echo keeps other positive limits and their revisions when both settings are omitted. Unlimited history still requires explicit configuration.

The metric ring also defaults to 2,000. Set `--metric-history-limit=1000` to avoid resizing existing 1,000-sample rings. Resizing blocks metric writes and can require extra disk space. Schedule it during low traffic. If initialization fails, correct the settings and restart. A committed reduction is irreversible without a backup.

### Ping history migration

Migration 014 moves plain successful pings into per-signal chunks and preserves their timeline IDs. Execution summaries and events referenced by deliveries remain in the event table. Stop old writers, back up the database and budget for the data rewrite, temporary sort space and WAL. Start the maintenance role with the desired ping limit before resuming ingestion. The migration preserves all timestamps until maintenance initializes the shared limit. Reducing the limit permanently discards older timestamps. Changing it rewrites the ring under a write lock, so schedule changes during quiet periods.

Migration 015 adds a revision to the shared ping limit. During the first upgrade, keep the existing limit on every replica. The first maintenance process records the revision (default `0`). Finish upgrading all replicas before [changing the limit](maintenance.md#changing-the-ping-limit). When rolling back, keep the current revision and limit on versions that support them. A binary that predates revisions cannot change a versioned limit.
