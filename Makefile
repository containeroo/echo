.DEFAULT_GOAL := help

## Tool Versions

# renovate: datasource=github-releases depName=golangci/golangci-lint
GOLANGCI_LINT_VERSION ?= v2.16.0

# renovate: datasource=github-releases depName=gi8lino/dev-tools
DEV_TOOLS_VERSION ?= v0.9.0

# renovate: datasource=github-releases depName=kumbuka-me/cli
KUMBUKA_CLI_VERSION ?= v0.22.2
KUMBUKA_CLI := bin/.kumbuka/$(KUMBUKA_CLI_VERSION)/kumbuka-cli
KUMBUKA_CLI_ASSET ?= kumbuka-cli_{version}_{os}_{arch}.tar.gz

NPM ?= npm
NPX ?= npx
NODE_DEPS := node_modules/.echo-installed
FRONTEND_BUNDLE := web/static/js/app.js web/static/js/scalar.js web/static/js/api-reference.js
FRONTEND_STAMP := web/static/js/.echo-built
FRONTEND_SOURCES := $(shell find web/src -type f -o -type d)

SETUP_TOKEN ?= development-setup-token-0123456789abcdef

## Shared development tools

include bin/dev-tools.mk
include $(call dev-tools-module,tag)
include $(call dev-tools-module,port)
include $(call dev-tools-module,browser)
include $(call dev-tools-module,help)

##@ Assets
DEV_TOOLS_BIN = bin
FAVICON_GENERATE := $(DEV_TOOLS_BIN)/favicon-generate
FAVICON_SOURCE ?= docs/assets/echo.svg
FAVICON_SIZES ?= 16x16 32x32
SVG_TO_PNG := $(DEV_TOOLS_BIN)/svg-to-png
LOGO_SOURCE ?= docs/assets/echo.svg
LOGO_PNG ?= docs/assets/favicon.png
LOGO_PNG_WIDTH ?= 1200

$(FAVICON_GENERATE): | $(DEV_TOOLS_BIN)
	$(call download-dev-tool,favicon-generate,$@)

.PHONY: logo-png
logo-png: $(SVG_TO_PNG) $(LOGO_SOURCE) ## Generate a PNG version of the logo.
	$(call run-tool,$(SVG_TO_PNG),--width "$(LOGO_PNG_WIDTH)" "$(LOGO_SOURCE)" "$(LOGO_PNG)")

.PHONY: favicon
favicon: $(FAVICON_GENERATE) $(FAVICON_SOURCE) ## Generate Web UI and documentation favicons from the logo.
	$(call run-tool,$(FAVICON_GENERATE),--apple-touch "$(FAVICON_SOURCE)" "docs/assets" $(FAVICON_SIZES))

## Project-local tools

GOLANGCI_LINT := bin/golangci-lint

## Build Configuration

BINARY ?= echo
COMMAND ?= ./cmd/echo
GO_PACKAGES := ./cmd/... ./internal/... ./docs/... ./icons/... ./templates/... ./web/... ./test/benchmark/... ./test/integration/...
BUILD_VERSION ?= dev
LDFLAGS ?= -s -w -X main.Version=$(BUILD_VERSION)
RUN_ARGS ?= "--config-directory=./deploy/configuration/"
E2E_ARGS ?=

## Development

COMPOSE_PROJECT ?= $(notdir $(CURDIR))
COMPOSE_FILE := deploy/docker-compose.yaml
DB_CONTAINER_NAME ?= echo-db

ECHO_ASSIGNED_PORT ?= $(call dev-port,app)
ECHO_MANAGEMENT_ASSIGNED_PORT ?= $(call dev-port,management)
DB_ASSIGNED_PORT ?= $(call dev-port,postgres)
PUBLIC_URL ?= http://127.0.0.1:$(ECHO_ASSIGNED_PORT)

##@ Development

.PHONY: ports-reset
ports-reset: $(DEV_PORT) ## Clear saved ports after stopping local services.
	$(call run-tool,$(DEV_PORT),--reset)

.PHONY: ports
ports: $(DEV_PORT) ## Print selected local development ports.
	@$(DEV_PORT) app --port "$(ECHO_ASSIGNED_PORT)" > /dev/null
	@$(DEV_PORT) management --port "$(ECHO_MANAGEMENT_ASSIGNED_PORT)" > /dev/null
	@$(DEV_PORT) postgres --port "$(DB_ASSIGNED_PORT)" > /dev/null
	@echo "Echo: $(PUBLIC_URL)/"
	@echo "Management: http://127.0.0.1:$(ECHO_MANAGEMENT_ASSIGNED_PORT)/"
	@echo "Postgres: 127.0.0.1:$(DB_ASSIGNED_PORT)"

# Reuse the local encryption key for both Compose interpolation and the Go process.
.PHONY: dev-key
dev-key:
	@if [ -z "$$ECHO__RECEIVER_ENCRYPTION_KEY" ]; then \
		if [ ! -f .dev-receiver-key ]; then \
			(umask 077 && tmp=$$(mktemp .dev-receiver-key.XXXXXX) && openssl rand -base64 24 > "$$tmp" && (ln "$$tmp" .dev-receiver-key || test -s .dev-receiver-key) && rm "$$tmp") || exit 1; \
		fi; \
		test "$$(LC_ALL=C printf %s "$$(cat .dev-receiver-key)" | wc -c | tr -d '[:space:]')" = 32 || { echo "Local receiver encryption key must be exactly 32 bytes; see docs/content/administration/upgrading.md" >&2; exit 1; }; \
	fi

.PHONY: postgres
postgres: ports dev-key ## Run PostgreSQL locally.
	@echo "Starting PostgreSQL on dynamic host port: $(DB_ASSIGNED_PORT)"
	@POSTGRES_PASSWORD=echo \
		ECHO__RECEIVER_ENCRYPTION_KEY="$${ECHO__RECEIVER_ENCRYPTION_KEY:-$$(cat .dev-receiver-key)}" \
		ECHO__SETUP_TOKEN="$(SETUP_TOKEN)" \
		ECHO_POSTGRES_PORT="$(DB_ASSIGNED_PORT)" \
		ECHO_PORT="$(ECHO_ASSIGNED_PORT)" \
		ECHO__PUBLIC_URL="$(PUBLIC_URL)" \
		docker compose -f $(COMPOSE_FILE) -p $(COMPOSE_PROJECT) up -d --no-deps --wait --wait-timeout 60 $(DB_CONTAINER_NAME)

.PHONY: dev-build
dev-build: ports frontend ## Build development assets.

.PHONY: serve
serve: ports frontend dev-key ## Run Echo using the saved ports.
	@echo "Starting Echo application..."
	@ECHO__RECEIVER_ENCRYPTION_KEY="$${ECHO__RECEIVER_ENCRYPTION_KEY:-$$(cat .dev-receiver-key)}" \
		go run $(COMMAND) \
		--listen-address="127.0.0.1:$(ECHO_ASSIGNED_PORT)" \
		--management-listen-address="127.0.0.1:$(ECHO_MANAGEMENT_ASSIGNED_PORT)" \
		--public-url="$(PUBLIC_URL)" \
		--log-format=text \
		--access-log \
		--debug \
		--metrics \
		--database-url="postgres://echo:echo@127.0.0.1:$(DB_ASSIGNED_PORT)/echo?sslmode=disable" \
		--setup-token="$(SETUP_TOKEN)" \
		$(RUN_ARGS)

.PHONY: open
open: ports $(OPEN_BROWSER) ## Open Echo in the browser.
	$(call run-tool,$(OPEN_BROWSER),"$(PUBLIC_URL)/")

.PHONY: run
run: postgres $(OPEN_BROWSER) ## Build, start services, and run Echo.
	@$(OPEN_BROWSER) "$(PUBLIC_URL)/" & \
	browser_pid=$$!; \
	trap 'kill "$$browser_pid" 2>/dev/null || true' EXIT; \
	$(MAKE) serve RUN_ARGS="$(RUN_ARGS)"

##@ Build

.PHONY: build
build: frontend ## Build the Echo binary with embedded assets.
	go build -ldflags="$(LDFLAGS)" -o $(BINARY) $(COMMAND)

.PHONY: vet
vet: frontend ## Run Go static analysis.
	go vet $(GO_PACKAGES)

.PHONY: clean
clean: ## Clean generated application files.
	rm -f $(BINARY) coverage.out coverage.html $(FRONTEND_BUNDLE) $(FRONTEND_STAMP)

##@ Documentation

SITE_CONFIG ?= docs/site.yaml
DOCS_BUILD_ARGS ?=
DOCS_LISTEN_ADDRESS ?= 127.0.0.1:8000

.PHONY: build-docs
build-docs: cli ## Build the static documentation site.
	$(call run-tool,$(KUMBUKA_CLI),build --config "$(SITE_CONFIG)" $(DOCS_BUILD_ARGS))

.PHONY: serve-docs
serve-docs: cli ## Build, watch, and serve the documentation locally.
	$(call run-tool,$(KUMBUKA_CLI),serve --config "$(SITE_CONFIG)" --listen-address "$(DOCS_LISTEN_ADDRESS)")

$(KUMBUKA_CLI): $(GITHUB_RELEASE_INSTALL)
	@mkdir -p "$(dir $@)"
	@$(GITHUB_RELEASE_INSTALL) \
		--repo kumbuka-me/cli \
		--tag "$(KUMBUKA_CLI_VERSION)" \
		--asset "$(KUMBUKA_CLI_ASSET)" \
		--binary kumbuka-cli \
		--target "$@"

.PHONY: cli
cli: $(KUMBUKA_CLI) ## Install the pinned Kumbuka CLI.

##@ Testing

.PHONY: test
test: test-backend test-frontend ## Run Go tests and strict TypeScript checks.

.PHONY: test-backend
test-backend: vet ## Run backend unit tests.
	go test -covermode=atomic -count=1 -parallel=4 -timeout=5m $(GO_PACKAGES)

.PHONY: test-reliability
test-reliability: ## Run race-enabled tests against an isolated PostgreSQL database.
	sh test/reliability.sh

.PHONY: test-frontend
test-frontend: frontend typecheck-playwright ## Type-check the application and browser tests.

.PHONY: check
check: test lint ## Run unit tests, frontend checks and linting.

.PHONY: check-all
check-all: check test-reliability test-e2e ## Run every test suite and linting.

.PHONY: cover
cover: frontend ## Display Go test coverage.
	go test -coverprofile=coverage.out -covermode=atomic -count=1 -parallel=4 -timeout=5m $(GO_PACKAGES)
	go tool cover -html=coverage.out

.PHONY: cover-all
cover-all: frontend ## Measure cross-package coverage with a disposable PostgreSQL database.
	sh test/reliability.sh --coverage $(GO_PACKAGES)
	go tool cover -html=coverage.out

##@ Benchmarks

BENCH_SIGNALS ?= 10000
BENCH_CONCURRENCY ?= 64
BENCH_DURATION ?= 30s
BENCH_WARMUP ?= 5s
BENCH_REPLICAS ?= 1
BENCH_LAYOUT ?= combined
BENCH_CPUS ?=
BENCH_MEMORY ?=
BENCH_DB_CONNECTIONS ?= 32
BENCH_POSTGRES_IMAGE ?= postgres:19
BENCH_WAL_COMPRESSION ?=
BENCH_MAX_WAL_SIZE ?=
BENCH_KEEP_DATABASE ?= false
BENCH_HISTORY_PER_SIGNAL ?= 0
BENCH_EXPIRED_HISTORY_PER_SIGNAL ?= 0
BENCH_EVENT_AGE_INDEX ?= btree
BENCH_PING_HISTORY_LIMIT ?= 0
BENCH_ANALYZE_AFTER_WARMUP ?= false
BENCH_EXPLAIN ?= false
BENCH_EXPLAIN_SAMPLE_RATE ?= 0.001
BENCH_DIAGNOSTICS ?= false
BENCH_DIAGNOSTICS_INTERVAL ?= 1s
BENCH_CHECKPOINT_TIMEOUT ?=
BENCH_RESULTS_DIR ?= test/benchmark/results
BENCH_OUTPUT ?=
BENCH_ROUND ?=
BENCH_OUTAGE_SIGNALS ?= 10000
BENCH_EXPECTED_BATCH_SIZE ?= 0
BENCH_INGESTION_BATCH_SIZE ?= 0
BENCH_INGESTION_BATCH_DELAY ?= 2ms
BENCH_INGESTION_WORKERS ?= 4
BENCH_INGESTION_QUEUE_SIZE ?= 4096
BENCH_PROFILE ?= off
BENCH_PROFILE_DURATION ?= 20s
BASELINE ?= baseline.json
CANDIDATE ?= optimized.json

.PHONY: benchmark-ping
benchmark-ping: BENCH_OUTAGE := 0
benchmark-ping: ## Measure committed HTTP ping throughput against an isolated Echo stack.

.PHONY: benchmark-scheduler
benchmark-scheduler: BENCH_OUTAGE := $(BENCH_OUTAGE_SIGNALS)
benchmark-scheduler: ## Measure overdue processing while healthy signals receive pings.

benchmark-ping benchmark-scheduler:
	@BENCH_SIGNALS="$(BENCH_SIGNALS)" \
		BENCH_CONCURRENCY="$(BENCH_CONCURRENCY)" \
		BENCH_DURATION="$(BENCH_DURATION)" \
		BENCH_WARMUP="$(BENCH_WARMUP)" \
		BENCH_REPLICAS="$(BENCH_REPLICAS)" \
		BENCH_LAYOUT="$(BENCH_LAYOUT)" \
		BENCH_CPUS="$(BENCH_CPUS)" \
		BENCH_MEMORY="$(BENCH_MEMORY)" \
		BENCH_DB_CONNECTIONS="$(BENCH_DB_CONNECTIONS)" \
		BENCH_POSTGRES_IMAGE="$(BENCH_POSTGRES_IMAGE)" \
		BENCH_WAL_COMPRESSION="$(BENCH_WAL_COMPRESSION)" \
		BENCH_MAX_WAL_SIZE="$(BENCH_MAX_WAL_SIZE)" \
		BENCH_CHECKPOINT_TIMEOUT="$(BENCH_CHECKPOINT_TIMEOUT)" \
		BENCH_KEEP_DATABASE="$(BENCH_KEEP_DATABASE)" \
		BENCH_HISTORY_PER_SIGNAL="$(BENCH_HISTORY_PER_SIGNAL)" \
		BENCH_EXPIRED_HISTORY_PER_SIGNAL="$(BENCH_EXPIRED_HISTORY_PER_SIGNAL)" \
		BENCH_EVENT_AGE_INDEX="$(BENCH_EVENT_AGE_INDEX)" \
		BENCH_PING_HISTORY_LIMIT="$(BENCH_PING_HISTORY_LIMIT)" \
		BENCH_ANALYZE_AFTER_WARMUP="$(BENCH_ANALYZE_AFTER_WARMUP)" \
		BENCH_EXPLAIN="$(BENCH_EXPLAIN)" \
		BENCH_EXPLAIN_SAMPLE_RATE="$(BENCH_EXPLAIN_SAMPLE_RATE)" \
		BENCH_DIAGNOSTICS="$(BENCH_DIAGNOSTICS)" \
		BENCH_DIAGNOSTICS_INTERVAL="$(BENCH_DIAGNOSTICS_INTERVAL)" \
		BENCH_RESULTS_DIR="$(BENCH_RESULTS_DIR)" \
		BENCH_OUTPUT="$(BENCH_OUTPUT)" \
		BENCH_ROUND="$(BENCH_ROUND)" \
		BENCH_OUTAGE_SIGNALS="$(BENCH_OUTAGE)" \
		BENCH_EXPECTED_BATCH_SIZE="$(BENCH_EXPECTED_BATCH_SIZE)" \
		BENCH_INGESTION_BATCH_SIZE="$(BENCH_INGESTION_BATCH_SIZE)" \
		BENCH_INGESTION_BATCH_DELAY="$(BENCH_INGESTION_BATCH_DELAY)" \
		BENCH_INGESTION_WORKERS="$(BENCH_INGESTION_WORKERS)" \
		BENCH_INGESTION_QUEUE_SIZE="$(BENCH_INGESTION_QUEUE_SIZE)" \
		BENCH_PROFILE="$(BENCH_PROFILE)" \
		BENCH_PROFILE_DURATION="$(BENCH_PROFILE_DURATION)" \
		sh test/benchmark/run.sh

.PHONY: benchmark-compare
benchmark-compare: ## Compare two verified benchmark JSON reports.
	go run ./test/benchmark/cmd/compare --baseline "$(BENCH_RESULTS_DIR)/$(BASELINE)" --candidate "$(BENCH_RESULTS_DIR)/$(CANDIDATE)"

##@ Assets

.PHONY: screenshots
screenshots: playwright typecheck-playwright ## Generate documentation screenshots against an isolated Echo stack.
	$(NPM) run screenshots

.PHONY: playwright
playwright: node-deps ## Install Playwright Chromium.
	$(NPX) --no-install playwright install chromium

.PHONY: test-e2e
test-e2e: playwright typecheck-playwright ## Run browser integration tests (E2E_ARGS for filters and options).
	$(NPM) run test:e2e -- $(E2E_ARGS)

.PHONY: test-e2e-auth
test-e2e-auth: playwright typecheck-playwright ## Run trusted-proxy and Keycloak OIDC browser integration tests.
	$(NPM) run test:e2e -- proxy-auth.spec.ts oidc-auth.spec.ts $(E2E_ARGS)

.PHONY: test-e2e-ui
test-e2e-ui: playwright typecheck-playwright ## Open the interactive Playwright test runner.
	$(NPM) run test:e2e:ui -- $(E2E_ARGS)

##@ Frontend

$(NODE_DEPS): package.json package-lock.json
	$(NPM) ci --include=dev
	@touch "$@"

.PHONY: node-deps
node-deps: $(NODE_DEPS) ## Install pinned frontend and Playwright dependencies.

# Rebuild if a generated asset is missing, even when the stamp still exists.
ifneq ($(words $(wildcard $(FRONTEND_BUNDLE))),$(words $(FRONTEND_BUNDLE)))
.PHONY: frontend-missing
$(FRONTEND_STAMP): frontend-missing
endif

# The source directories are prerequisites too, so deleting a file invalidates the stamp.
$(FRONTEND_STAMP): $(NODE_DEPS) $(FRONTEND_SOURCES) package.json tsconfig.json Makefile
	$(NPM) run build
	@touch "$@"

.PHONY: frontend
frontend: $(FRONTEND_STAMP) ## Type-check and bundle the embedded frontend when changed.

.PHONY: frontend-watch
frontend-watch: node-deps ## Rebuild frontend assets as TypeScript changes (restart Go to re-embed).
	$(NPM) run watch

.PHONY: typecheck
typecheck: node-deps ## Check frontend and Playwright TypeScript.
	$(NPM) run typecheck

.PHONY: typecheck-playwright
typecheck-playwright: node-deps ## Type-check the browser test code.
	$(NPX) --no-install tsc -p test/playwright/tsconfig.json

.PHONY: web
web: frontend ## Build embedded frontend assets.

.PHONY: check-web
check-web: test-frontend ## Check frontend TypeScript and bundle.

##@ Formatting

.PHONY: fmt
fmt: fmt-go fmt-web ## Format authored source.

.PHONY: fmt-go
fmt-go: ## Format Go code.
	go fmt $(GO_PACKAGES)

.PHONY: fmt-web
fmt-web: ## Format CSS and TypeScript source.
	$(NPX) prettier --write "web/static/css/*.css" "web/src/**/*.ts" "test/playwright/**/*.ts" playwright.config.ts

.PHONY: modernize
modernize: frontend ## Preview Go modernization opportunities.
	go fix -diff $(GO_PACKAGES)

.PHONY: modernize-fix
modernize-fix: frontend ## Apply Go modernization fixes.
	go fix $(GO_PACKAGES)

##@ Linting

.PHONY: lint
lint: lint-go check-web ## Run all linters.

.PHONY: lint-go
lint-go: frontend golangci-lint ## Run golangci-lint.
	$(GOLANGCI_LINT) run

.PHONY: lint-fix
lint-fix: frontend golangci-lint ## Run golangci-lint and apply fixes.
	$(GOLANGCI_LINT) run --fix

##@ Dependencies

.PHONY: download
download: dev-tools ## Download project dependencies.
	go mod download

.PHONY: dev-tools
dev-tools: $(DEV_PORT) $(OPEN_BROWSER) $(DEV_TAG) $(MAKE_HELP) $(GO_INSTALL_TOOL) ## Download pinned development tools.

.PHONY: golangci-lint
golangci-lint: $(GO_INSTALL_TOOL) ## Download golangci-lint locally if necessary.
	@$(GO_INSTALL_TOOL) \
		--target "$(GOLANGCI_LINT)" \
		--package github.com/golangci/golangci-lint/v2/cmd/golangci-lint \
		--tool-version "$(GOLANGCI_LINT_VERSION)"
