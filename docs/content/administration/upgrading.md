# Upgrading

The application listener no longer accepts reports. Route the `/ping` subtree under any configured route prefix to the ingestion listener (default port 8082), or update clients to use the new address. Generated ping links inherit `ECHO__PUBLIC_URL`. Set `ECHO__INGESTION_PUBLIC_URL` on server replicas when reports use a different host or port.

Echo is under active development. Databases initialized with development schemas before the current `001_fresh_baseline.sql` lineage cannot be upgraded automatically. Existing databases on the current migration lineage upgrade in place.

For incompatible pre-baseline databases, stop all Echo processes and initialize a new empty database before starting this version. Echo creates its schema at startup. All replicas sharing a database must run the same version and use the same receiver encryption key.

Reinitializing a database removes its users, configuration, receivers, signals and history. Back up any existing data and the receiver encryption key before replacing a database. Reapply your desired configuration and create the initial administrator in the new database.

## Batching defaults

Ordinary ping batching is enabled by default (64 pings, 2ms maximum collection delay, two workers and a 4096-request queue). Set `ECHO__INGESTION_BATCH_SIZE=0` to retain synchronous ingestion. The default scheduler transaction limit is now 256 distinct signals; set `ECHO__SCHEDULER_BATCH_SIZE=100` to retain the previous limit. Explicit environment variables or flags continue to override the defaults. These settings do not themselves require a database migration. See [Configuration](configuration.md) for details.

## Runtime degradation detection

Migration 005 adds the persistent runtime baseline reset cutoff and a non-notifying reset event. It preserves existing execution history and detector state. Stop old replicas and back up PostgreSQL before upgrading.

Migration 004 adds opt-in runtime degradation settings, a small independent detector-state table, comparison metadata on completed runs and two notification event kinds. Databases on the current 001–003 migration lineage upgrade in place; no reset is required for this feature. Stop all Echo processes before upgrading to avoid mixed-version writers. Existing signals remain disabled by default. The migration builds a partial index on measured successful runs and validates the event-kind constraint, which can take time on large databases. Back up the database and schedule the upgrade accordingly.

## Ping history migration

Migration 014 moves plain successful pings into per-signal chunks and preserves their timeline IDs. Execution summaries and events referenced by deliveries remain in the event table. Stop old writers, back up the database and budget for the data rewrite, temporary sort space and WAL. Start the maintenance role with the desired ping limit before resuming ingestion. The migration preserves all timestamps until maintenance initializes the shared limit. Reducing the limit permanently discards older timestamps. Changing it rewrites the ring under a write lock, so schedule changes during quiet periods.

Migration 015 adds a revision to the shared ping limit. During the first upgrade, keep the existing limit on every replica. The first maintenance process records the revision (default `0`). Finish upgrading all replicas before [changing the limit](maintenance.md#changing-the-ping-limit). When rolling back, keep the current revision and limit on versions that support them. A binary that predates revisions cannot change a versioned limit.

## Optional history partitioning

For databases already on the current 001 fresh baseline and 002 receiver lease migration, Echo applies 003 at startup without resetting data. It changes the signal state fillfactor from 80 to 70. This reserves more space for same-page updates as pages fill, at the cost of a larger working set.

The optional `deploy/postgres/partition-history.sql` script distributes all signal events across four hash partitions by event ID. This preserves globally unique delivery references. Per-signal and age queries can touch every partition. Test ingestion, history reads and retention on a restored copy first. Leave the default table in place unless measurements justify conversion.

Use only on an unmodified schema at version 005, 006, 014 or 015. Back up the database, stop all Echo processes and allow disk space for a full copy, indexes and WAL. The script replaces the event table under exclusive locks. Custom grants, triggers and policies are not copied. From the repository root, connect as the schema owner with the Echo schema first in the search path.

```sh
psql "$DATABASE_URL" -X -v ON_ERROR_STOP=1 -f deploy/postgres/partition-history.sql
```

Errors abort the transaction. Verify event counts and delivery references before restarting Echo. To reverse a committed conversion before accepting new writes, restore the backup.
