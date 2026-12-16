##@ Benchmarks

# Export overrides; the Go harness owns the shared fixture defaults.
BENCH_RUNNER ?= go run ./test/benchmark/cmd/harness
BENCH_RESULTS_DIR ?= test/benchmark/results

# Workload
export BENCH_SIGNALS BENCH_CONCURRENCY BENCH_DURATION \
	BENCH_WARMUP BENCH_CLIENT_LOCATION BENCH_OUTAGE_SIGNALS \
	BENCH_EXPECTED_BATCH_SIZE BENCH_SCHEDULER_BATCH_SIZE

# Deployment and database
export BENCH_REPLICAS BENCH_LAYOUT BENCH_CPUS \
	BENCH_MEMORY BENCH_DB_CONNECTIONS BENCH_POSTGRES_IMAGE \
	BENCH_WAL_COMPRESSION BENCH_MAX_WAL_SIZE BENCH_CHECKPOINT_TIMEOUT \
	BENCH_KEEP_DATABASE

# History fixtures
export BENCH_HISTORY_PER_SIGNAL BENCH_EXPIRED_HISTORY_PER_SIGNAL BENCH_EVENT_AGE_INDEX \
	BENCH_PING_HISTORY_LIMIT

# Ingestion
export BENCH_INGESTION_BATCH_SIZE BENCH_INGESTION_BATCH_DELAY BENCH_INGESTION_WORKERS \
	BENCH_INGESTION_QUEUE_SIZE

# Diagnostics
export BENCH_ANALYZE_AFTER_WARMUP BENCH_EXPLAIN BENCH_EXPLAIN_SAMPLE_RATE \
	BENCH_DIAGNOSTICS BENCH_DIAGNOSTICS_INTERVAL BENCH_PROFILE \
	BENCH_PROFILE_DURATION

# Reports and suite progress
export BENCH_RESULTS_DIR BENCH_OUTPUT BENCH_ROUND BENCH_SUMMARY

BASELINE ?= baseline.json
CANDIDATE ?= optimized.json

.PHONY: benchmark-ping
benchmark-ping: ## Measure committed HTTP ping throughput against an isolated Echo stack.

.PHONY: benchmark-scheduler
benchmark-scheduler: ## Measure overdue processing while healthy signals receive pings.
	@BENCH_OUTAGE_SIGNALS="$${BENCH_OUTAGE_SIGNALS:-10000}" $(BENCH_RUNNER)

benchmark-combined benchmark-distributed benchmark-throughput: BENCH_SUMMARY := $(or $(BENCH_SUMMARY),true)

# Use identical process and workload budgets for the one-minute role presets.
benchmark-combined benchmark-distributed: BENCH_REPLICAS := $(or $(BENCH_REPLICAS),4)
benchmark-combined benchmark-distributed: BENCH_DURATION := $(or $(BENCH_DURATION),60s)
benchmark-combined benchmark-distributed: BENCH_CLIENT_LOCATION := $(or $(BENCH_CLIENT_LOCATION),docker)
benchmark-combined benchmark-distributed: BENCH_CONCURRENCY := $(or $(BENCH_CONCURRENCY),256)
benchmark-combined benchmark-distributed: BENCH_CPUS := $(or $(BENCH_CPUS),1)
benchmark-combined benchmark-distributed: BENCH_MEMORY := $(or $(BENCH_MEMORY),512m)

.PHONY: benchmark-combined
benchmark-combined: override BENCH_LAYOUT := combined
benchmark-combined: BENCH_OUTPUT := $(or $(BENCH_OUTPUT),combined.json)
benchmark-combined: ## Benchmark combined roles for one minute and print verified statistics.

.PHONY: benchmark-distributed
benchmark-distributed: override BENCH_LAYOUT := split
benchmark-distributed: BENCH_OUTPUT := $(or $(BENCH_OUTPUT),distributed.json)
benchmark-distributed: ## Benchmark distributed roles for one minute and print verified statistics.

# Reproduce the documented high-throughput profile independently of generic defaults.
.PHONY: benchmark-throughput
benchmark-throughput: override BENCH_LAYOUT := split
benchmark-throughput: BENCH_REPLICAS := $(or $(BENCH_REPLICAS),6)
benchmark-throughput: BENCH_DB_CONNECTIONS := $(or $(BENCH_DB_CONNECTIONS),72)
benchmark-throughput: BENCH_CLIENT_LOCATION := $(or $(BENCH_CLIENT_LOCATION),docker)
benchmark-throughput: BENCH_CPUS := $(or $(BENCH_CPUS),1)
benchmark-throughput: BENCH_MEMORY := $(or $(BENCH_MEMORY),512m)
benchmark-throughput: BENCH_POSTGRES_IMAGE := $(or $(BENCH_POSTGRES_IMAGE),postgres:19)
benchmark-throughput: BENCH_SIGNALS := $(or $(BENCH_SIGNALS),100000)
benchmark-throughput: BENCH_CONCURRENCY := $(or $(BENCH_CONCURRENCY),1024)
benchmark-throughput: BENCH_HISTORY_PER_SIGNAL := $(or $(BENCH_HISTORY_PER_SIGNAL),100)
benchmark-throughput: BENCH_EXPIRED_HISTORY_PER_SIGNAL := $(or $(BENCH_EXPIRED_HISTORY_PER_SIGNAL),0)
benchmark-throughput: BENCH_EVENT_AGE_INDEX := $(or $(BENCH_EVENT_AGE_INDEX),btree)
benchmark-throughput: BENCH_PING_HISTORY_LIMIT := $(or $(BENCH_PING_HISTORY_LIMIT),0)
benchmark-throughput: BENCH_WARMUP := $(or $(BENCH_WARMUP),15s)
benchmark-throughput: BENCH_DURATION := $(or $(BENCH_DURATION),60s)
benchmark-throughput: BENCH_ANALYZE_AFTER_WARMUP := $(or $(BENCH_ANALYZE_AFTER_WARMUP),true)
benchmark-throughput: BENCH_DIAGNOSTICS := $(or $(BENCH_DIAGNOSTICS),true)
benchmark-throughput: BENCH_EXPLAIN := $(or $(BENCH_EXPLAIN),false)
benchmark-throughput: BENCH_PROFILE := $(or $(BENCH_PROFILE),off)
benchmark-throughput: BENCH_WAL_COMPRESSION := $(or $(BENCH_WAL_COMPRESSION),lz4)
benchmark-throughput: BENCH_MAX_WAL_SIZE := $(or $(BENCH_MAX_WAL_SIZE),16GB)
benchmark-throughput: BENCH_INGESTION_BATCH_SIZE := $(or $(BENCH_INGESTION_BATCH_SIZE),128)
benchmark-throughput: BENCH_INGESTION_BATCH_DELAY := $(or $(BENCH_INGESTION_BATCH_DELAY),5ms)
benchmark-throughput: BENCH_INGESTION_WORKERS := $(or $(BENCH_INGESTION_WORKERS),2)
benchmark-throughput: BENCH_INGESTION_QUEUE_SIZE := $(or $(BENCH_INGESTION_QUEUE_SIZE),4096)
benchmark-throughput: BENCH_SCHEDULER_BATCH_SIZE := $(or $(BENCH_SCHEDULER_BATCH_SIZE),100)
benchmark-throughput: BENCH_OUTPUT := $(or $(BENCH_OUTPUT),throughput.json)
benchmark-throughput: ## Reproduce the documented high-throughput workload for one minute.

benchmark-ping benchmark-combined benchmark-distributed benchmark-throughput:
	@BENCH_OUTAGE_SIGNALS=0 $(BENCH_RUNNER)

.PHONY: benchmark-compare
benchmark-compare: ## Compare two verified benchmark JSON reports.
	@go run ./test/benchmark/cmd/runner compare --baseline "$(or $(BENCH_RESULTS_DIR),test/benchmark/results)/$(BASELINE)" --candidate "$(or $(BENCH_RESULTS_DIR),test/benchmark/results)/$(CANDIDATE)"

.PHONY: test-benchmark-runner
test-benchmark-runner: ## Test benchmark fixture orchestration without Docker.
	@set -eu; tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT INT TERM; \
		go build -o "$$tmp/harness" ./test/benchmark/cmd/harness; \
		sh test/benchmark/testdata/runner.sh "$$tmp/harness"
