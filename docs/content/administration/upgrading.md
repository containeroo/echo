# Upgrading

Echo is under active development. This version requires a fresh PostgreSQL database; databases initialized with earlier development schemas cannot be upgraded automatically.

Stop all Echo processes and initialize a new empty database before starting this version. Echo creates its schema at startup. All replicas sharing a database must run the same version and use the same receiver encryption key.

Reinitializing a database removes its users, configuration, receivers, signals and history. Back up any existing data and the receiver encryption key before replacing a database. Reapply your desired configuration and create the initial administrator in the new database.
