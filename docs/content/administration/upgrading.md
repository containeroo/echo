# Upgrading

Echo is under active development. This version requires a fresh PostgreSQL database; databases initialized with earlier development schemas cannot be upgraded automatically.

Stop all Echo processes and initialize a new empty database before starting this version. Echo creates its schema at startup. All replicas sharing a database must run the same version and use the same receiver encryption key.

Reinitializing a database removes its users, configuration, receivers, signals and history. Back up any existing data and the receiver encryption key before replacing a database. Reapply your desired configuration and create the initial administrator in the new database.

## Batching defaults

Ordinary ping batching is enabled by default (64 pings, 2ms maximum collection delay, two workers and a 4096-request queue). Set `ECHO__INGESTION_BATCH_SIZE=0` to retain synchronous ingestion. The default scheduler transaction limit is now 256 distinct signals; set `ECHO__SCHEDULER_BATCH_SIZE=100` to retain the previous limit. Explicit environment variables or flags continue to override the defaults. These settings do not themselves require a database migration. See [Configuration](configuration.md) for details.
