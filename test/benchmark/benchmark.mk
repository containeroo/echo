##@ Benchmarks

# Export overrides; the Go harness owns the shared fixture defaults.
BENCH_RUNNER ?= go run ./test/benchmark/cmd/harness
BENCH_RESULTS_DIR ?= test/benchmark/results

# Workload
export BENCH_BURST BENCH_SIGNALS BENCH_CONCURRENCY BENCH_DURATION \
	BENCH_WARMUP BENCH_CLIENT_LOCATION BENCH_OUTAGE_SIGNALS \
	BENCH_EXPECTED_BATCH_SIZE BENCH_SCHEDULER_BATCH_SIZE

# Deployment and database
export BENCH_REPLICAS BENCH_LAYOUT BENCH_CPUS \
	BENCH_MEMORY BENCH_DB_CONNECTIONS BENCH_POSTGRES_IMAGE \
	BENCH_WAL_COMPRESSION BENCH_MAX_WAL_SIZE BENCH_CHECKPOINT_TIMEOUT \
	BENCH_KEEP_DATABASE

export BENCH_POSTGRES_CPUS BENCH_POSTGRES_MEMORY BENCH_POSTGRES_SHARED_BUFFERS BENCH_POSTGRES_WAL_BUFFERS BENCH_POSTGRES_MAX_CONNECTIONS

# History fixtures
export BENCH_SCATTER_HISTORY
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
export BENCH_REPEATS BENCH_REPORTS
export BENCH_RESULTS_DIR BENCH_OUTPUT BENCH_ROUND BENCH_SUMMARY BENCH_REPORT BENCH_SQL_WIDTH

BASELINE ?= baseline.json
CANDIDATE ?= optimized.json

.PHONY: benchmark-ping
benchmark-ping: ## Measure committed HTTP ping throughput against an isolated Echo stack.

.PHONY: benchmark-scheduler
benchmark-scheduler: ## Measure overdue processing while healthy signals receive pings.
	@BENCH_OUTAGE_SIGNALS="$${BENCH_OUTAGE_SIGNALS:-10000}" $(BENCH_RUNNER) run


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
THROUGHPUT_TARGETS := benchmark-burst benchmark-throughput benchmark-ingestion benchmark-performance
$(THROUGHPUT_TARGETS): override BENCH_LAYOUT := split
$(THROUGHPUT_TARGETS): BENCH_REPLICAS := $(or $(BENCH_REPLICAS),6)
$(THROUGHPUT_TARGETS): BENCH_DB_CONNECTIONS := $(or $(BENCH_DB_CONNECTIONS),72)
$(THROUGHPUT_TARGETS): BENCH_CLIENT_LOCATION := $(or $(BENCH_CLIENT_LOCATION),docker)
$(THROUGHPUT_TARGETS): BENCH_CPUS := $(or $(BENCH_CPUS),1)
$(THROUGHPUT_TARGETS): BENCH_MEMORY := $(or $(BENCH_MEMORY),512m)
$(THROUGHPUT_TARGETS): BENCH_POSTGRES_IMAGE := $(or $(BENCH_POSTGRES_IMAGE),postgres:19)
$(THROUGHPUT_TARGETS): BENCH_SIGNALS := $(or $(BENCH_SIGNALS),100000)
$(THROUGHPUT_TARGETS): BENCH_CONCURRENCY := $(or $(BENCH_CONCURRENCY),1024)
$(THROUGHPUT_TARGETS): BENCH_HISTORY_PER_SIGNAL := $(or $(BENCH_HISTORY_PER_SIGNAL),100)
$(THROUGHPUT_TARGETS): BENCH_EXPIRED_HISTORY_PER_SIGNAL := $(or $(BENCH_EXPIRED_HISTORY_PER_SIGNAL),0)
$(THROUGHPUT_TARGETS): BENCH_EVENT_AGE_INDEX := $(or $(BENCH_EVENT_AGE_INDEX),brin)
$(THROUGHPUT_TARGETS): BENCH_PING_HISTORY_LIMIT := $(or $(BENCH_PING_HISTORY_LIMIT),0)
$(THROUGHPUT_TARGETS): BENCH_WARMUP := $(or $(BENCH_WARMUP),15s)
$(THROUGHPUT_TARGETS): BENCH_DURATION := $(or $(BENCH_DURATION),60s)
$(THROUGHPUT_TARGETS): BENCH_ANALYZE_AFTER_WARMUP := $(or $(BENCH_ANALYZE_AFTER_WARMUP),true)
$(THROUGHPUT_TARGETS): BENCH_DIAGNOSTICS := $(or $(BENCH_DIAGNOSTICS),true)
$(THROUGHPUT_TARGETS): BENCH_EXPLAIN := $(or $(BENCH_EXPLAIN),false)
$(THROUGHPUT_TARGETS): BENCH_PROFILE := $(or $(BENCH_PROFILE),off)
$(THROUGHPUT_TARGETS): BENCH_WAL_COMPRESSION := $(or $(BENCH_WAL_COMPRESSION),lz4)
$(THROUGHPUT_TARGETS): BENCH_MAX_WAL_SIZE := $(or $(BENCH_MAX_WAL_SIZE),16GB)
$(THROUGHPUT_TARGETS): BENCH_INGESTION_BATCH_SIZE := $(or $(BENCH_INGESTION_BATCH_SIZE),128)
$(THROUGHPUT_TARGETS): BENCH_INGESTION_BATCH_DELAY := $(or $(BENCH_INGESTION_BATCH_DELAY),5ms)
$(THROUGHPUT_TARGETS): BENCH_INGESTION_WORKERS := $(or $(BENCH_INGESTION_WORKERS),2)
$(THROUGHPUT_TARGETS): BENCH_INGESTION_QUEUE_SIZE := $(or $(BENCH_INGESTION_QUEUE_SIZE),4096)
$(THROUGHPUT_TARGETS): BENCH_SCHEDULER_BATCH_SIZE := $(or $(BENCH_SCHEDULER_BATCH_SIZE),100)
benchmark-throughput: BENCH_OUTPUT := $(or $(BENCH_OUTPUT),throughput.json)
benchmark-throughput: ## Reproduce the documented high-throughput workload for one minute.

benchmark-ping benchmark-combined benchmark-distributed benchmark-throughput:
	@BENCH_OUTAGE_SIGNALS=0 $(BENCH_RUNNER) run

.PHONY: benchmark-burst
benchmark-burst: ## Schedule one ping per signal in four fixed arrival windows.
	@set -eu; run_burst() { \
		echo "Burst $$1 ($$2 signals in $$3)"; \
		BENCH_BURST=true BENCH_SIGNALS=$$2 BENCH_DURATION=$$3 \
			BENCH_WARMUP=0s BENCH_HISTORY_PER_SIGNAL=0 BENCH_EXPIRED_HISTORY_PER_SIGNAL=0 \
			BENCH_OUTAGE_SIGNALS=0 BENCH_PING_HISTORY_LIMIT=500 \
			BENCH_OUTPUT=burst-$$1.json $(BENCH_RUNNER) run; \
	}; \
	run_burst small 10000 1s; \
	run_burst medium 100000 1s; \
	run_burst large 500000 5s; \
	run_burst extreme 1000000 10s

.PHONY: benchmark-performance
benchmark-performance: ## Measure one process and four ingestion replicas for 1 and 15 minutes each.
	@set -eu; for duration in 1m 15m; do \
		for layout in combined split; do \
			replicas=1; if [ "$$layout" = split ]; then replicas=6; fi; \
			BENCH_LAYOUT=$$layout BENCH_REPLICAS=$$replicas BENCH_DURATION=$$duration \
				BENCH_OUTAGE_SIGNALS=0 BENCH_PING_HISTORY_LIMIT=500 \
				BENCH_OUTPUT=performance-$$layout-$$duration.json $(BENCH_RUNNER) run; \
		done; \
	done

.PHONY: benchmark-ingestion
benchmark-ingestion: ## Compare six ingestion configurations using the throughput workload.
	@BENCH_OUTAGE_SIGNALS=0 $(BENCH_RUNNER) ingestion

.PHONY: benchmark-summary
benchmark-summary: ## Compare verified reports selected by BENCH_REPORTS in BENCH_RESULTS_DIR.
	@$(BENCH_RUNNER) summary

.PHONY: benchmark-compare
benchmark-compare: ## Compare two verified benchmark JSON reports.
	@go run ./test/benchmark/cmd/runner compare --baseline "$(or $(BENCH_RESULTS_DIR),test/benchmark/results)/$(BASELINE)" --candidate "$(or $(BENCH_RESULTS_DIR),test/benchmark/results)/$(CANDIDATE)"

.PHONY: test-benchmark-runner
test-benchmark-runner: ## Test benchmark fixture orchestration without Docker.
	@set -eu; tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT INT TERM; \
		go build -o "$$tmp/harness" ./test/benchmark/cmd/harness; \
		sh test/benchmark/testdata/runner.sh "$$tmp/harness"

.PHONY: benchmark-retention
benchmark-retention: ## Compare B-tree and BRIN cleanup for scattered history and a large backlog.
	@set -eu; for scenario in scattered backlog; do \
		case "$$scenario" in \
			scattered) scatter=true; expired=10; duration=60s ;; \
			backlog) scatter=false; expired=50; duration=180s ;; \
		esac; \
		for index in btree brin; do \
			$(MAKE) benchmark-throughput BENCH_SIGNALS=100000 BENCH_PING_HISTORY_LIMIT=0 \
				BENCH_EVENT_AGE_INDEX=$$index BENCH_SCATTER_HISTORY=$$scatter \
				BENCH_HISTORY_PER_SIGNAL=$$((100 - expired)) BENCH_EXPIRED_HISTORY_PER_SIGNAL=$$expired \
				BENCH_DURATION=$$duration BENCH_OUTPUT=retention-$$scenario-$$index.json; \
		done; \
		$(MAKE) benchmark-compare BASELINE=retention-$$scenario-btree.json CANDIDATE=retention-$$scenario-brin.json; \
	done
