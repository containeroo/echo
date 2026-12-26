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

Only for development schemas predating `001_fresh_baseline.sql`, stop all Echo processes and initialize a new empty database before starting this version. Echo creates its schema at startup. All replicas sharing a database must run the same version and use the same receiver encryption key.

Reinitializing a database removes its users, configuration, receivers, signals and history. Back up any existing data and the receiver encryption key before replacing a database. Reapply your desired configuration and create the initial administrator in the new database.

## Batching defaults

Ordinary ping batching is enabled by default (64 pings, 2ms maximum collection delay, two workers and a 4096-request queue). Set `ECHO__INGESTION_BATCH_SIZE=0` to retain synchronous ingestion. The default scheduler transaction limit is now 256 distinct signals; set `ECHO__SCHEDULER_BATCH_SIZE=100` to retain the previous limit. Explicit environment variables or flags continue to override the defaults. These settings do not themselves require a database migration. See [Configuration](configuration.md) for details.

## Runtime degradation detection

Migration 005 adds the persistent runtime baseline reset cutoff and a non-notifying reset event. It preserves existing execution history and detector state. Stop old replicas and back up PostgreSQL before upgrading.

Migration 004 adds opt-in runtime degradation settings, a small independent detector-state table, comparison metadata on completed runs and two notification event kinds. Databases on the current 001–003 migration lineage upgrade in place; no reset is required for this feature. Stop all Echo processes before upgrading to avoid mixed-version writers. Existing signals remain disabled by default. The migration builds a partial index on measured successful runs and validates the event-kind constraint, which can take time on large databases. Back up the database and schedule the upgrade accordingly.

## Ping history migration

Migration 014 moves plain successful pings into per-signal chunks and preserves their timeline IDs. Execution summaries and events referenced by deliveries remain in the event table. Stop old writers, back up the database and budget for the data rewrite, temporary sort space and WAL. Start the maintenance role with the desired ping limit before resuming ingestion. The migration preserves all timestamps until maintenance initializes the shared limit. Reducing the limit permanently discards older timestamps. Changing it rewrites the ring under a write lock, so schedule changes during quiet periods.

Migration 015 adds a revision to the shared ping limit. During the first upgrade, keep the existing limit on every replica. The first maintenance process records the revision (default `0`). Finish upgrading all replicas before [changing the limit](maintenance.md#changing-the-ping-limit). When rolling back, keep the current revision and limit on versions that support them. A binary that predates revisions cannot change a versioned limit.

## Consolidated migrations

A consolidated baseline replaces all migrations through the revision recorded in its `echo:replaces-through` header. Empty databases execute the baseline. Existing databases at the replaced revision adopt the baseline without executing its SQL. Older databases must first upgrade using a release that includes the missing migrations. Back up PostgreSQL before upgrading; downgrading across a baseline is not supported.

Maintainers can run `make baseline-merge` to generate a candidate in `build/baseline`, then `make baseline-cleanup` to revalidate and install it. Both commands use disposable PostgreSQL containers.
