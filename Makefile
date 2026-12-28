.DEFAULT_GOAL := help

## Tool Versions

# renovate: datasource=github-releases depName=golangci/golangci-lint
GOLANGCI_LINT_VERSION ?= v2.16.0

# renovate: datasource=pypi depName=djlint versioning=pep440
DJLINT_VERSION ?= 1.54.20
DJLINT_VENV := bin/.djlint/$(DJLINT_VERSION)
DJLINT_BIN := $(DJLINT_VENV)/bin/djlint

# renovate: datasource=github-releases depName=gi8lino/dev-tools
DEV_TOOLS_VERSION ?= v0.9.0

# renovate: datasource=github-releases depName=kumbuka-me/cli
KUMBUKA_CLI_VERSION ?= v0.24.0
KUMBUKA_CLI := bin/.kumbuka/$(KUMBUKA_CLI_VERSION)/kumbuka-cli
KUMBUKA_CLI_ASSET ?= kumbuka-cli_{version}_{os}_{arch}.tar.gz

NPM ?= npm
NPX ?= npx
PYTHON ?= python3
DJLINT ?= $(if $(shell test -x "$(DJLINT_BIN)" && echo yes),$(DJLINT_BIN),djlint)
WEB_NODE_DEPS := web/node_modules/.echo-installed
PLAYWRIGHT_NODE_DEPS := test/e2e/node_modules/.echo-installed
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
GO_PACKAGES := ./cmd/... ./internal/... ./pkg/... ./docs/... ./icons/... ./templates/... ./web/... ./test/...
BUILD_VERSION ?= dev
LDFLAGS ?= -s -w -X main.Version=$(BUILD_VERSION)
RUN_ARGS ?= "--config-directory=./deploy/configuration/"
E2E_ARGS ?=

## Development

COMPOSE_PROJECT ?= $(notdir $(CURDIR))
COMPOSE_FILE := deploy/docker-compose.yaml
DISTRIBUTED_COMPOSE_FILE := deploy/docker-compose.distributed.yaml
DB_CONTAINER_NAME ?= echo-db
DEV_IMAGE ?= $(COMPOSE_PROJECT)-dev:local
DISTRIBUTED_SERVICES := echo-server echo-ingestion echo-scheduler echo-dispatcher echo-maintenance

ECHO_ASSIGNED_PORT ?= $(call dev-port,app)
ECHO_INGESTION_ASSIGNED_PORT ?= $(call dev-port,ingestion)
INGESTION_PUBLIC_URL ?= http://127.0.0.1:$(ECHO_INGESTION_ASSIGNED_PORT)
ECHO_STATUS_ASSIGNED_PORT ?= $(call dev-port,status)
STATUS_PUBLIC_URL ?= http://127.0.0.1:$(ECHO_STATUS_ASSIGNED_PORT)
ECHO_MANAGEMENT_ASSIGNED_PORT ?= $(call dev-port,management)
DB_ASSIGNED_PORT ?= $(call dev-port,postgres)
PUBLIC_URL ?= http://127.0.0.1:$(ECHO_ASSIGNED_PORT)

# Both local layouts use the same Compose project, credentials and assigned ports.
DEV_COMPOSE = POSTGRES_PASSWORD=echo \
	ECHO__RECEIVER_ENCRYPTION_KEY="$${ECHO__RECEIVER_ENCRYPTION_KEY:-$$(cat .dev-receiver-key)}" \
	ECHO__SETUP_TOKEN="$(SETUP_TOKEN)" \
	ECHO_POSTGRES_PORT="$(DB_ASSIGNED_PORT)" \
	ECHO_PORT="$(ECHO_ASSIGNED_PORT)" \
	ECHO_INGESTION_PORT="$(ECHO_INGESTION_ASSIGNED_PORT)" \
	ECHO_MANAGEMENT_PORT="$(ECHO_MANAGEMENT_ASSIGNED_PORT)" \
	ECHO__PUBLIC_URL="$(PUBLIC_URL)" \
	ECHO__INGESTION_PUBLIC_URL="$(INGESTION_PUBLIC_URL)" \
	ECHO_DEV_IMAGE="$(DEV_IMAGE)" \
	ECHO_BUILD_VERSION="$(BUILD_VERSION)" \
	docker compose -f $(COMPOSE_FILE) -f $(DISTRIBUTED_COMPOSE_FILE) -p $(COMPOSE_PROJECT)

DISTRIBUTED_UP = $(DEV_COMPOSE) up --no-build --no-deps --abort-on-container-exit $(DISTRIBUTED_SERVICES)

##@ Development

.PHONY: ports-reset
ports-reset: $(DEV_PORT) ## Clear saved ports after stopping local services.
	$(call run-tool,$(DEV_PORT),--reset)

.PHONY: ports
ports: $(DEV_PORT) ## Print selected local development ports.
	@$(DEV_PORT) app --port "$(ECHO_ASSIGNED_PORT)" > /dev/null
	@$(DEV_PORT) ingestion --port "$(ECHO_INGESTION_ASSIGNED_PORT)" > /dev/null
	@$(DEV_PORT) status --port "$(ECHO_STATUS_ASSIGNED_PORT)" > /dev/null
	@$(DEV_PORT) management --port "$(ECHO_MANAGEMENT_ASSIGNED_PORT)" > /dev/null
	@$(DEV_PORT) postgres --port "$(DB_ASSIGNED_PORT)" > /dev/null
	@echo "Echo: $(PUBLIC_URL)/"
	@echo "Ingestion: $(INGESTION_PUBLIC_URL)/"
	@echo "Status: $(STATUS_PUBLIC_URL)/"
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
	@$(DEV_COMPOSE) up -d --no-deps --wait --wait-timeout 60 $(DB_CONTAINER_NAME)

.PHONY: dev-build
dev-build: ports frontend ## Build development assets.

.PHONY: serve
serve: ports frontend dev-key ## Run Echo using the saved ports.
	@echo "Starting Echo application..."
	@ECHO__RECEIVER_ENCRYPTION_KEY="$${ECHO__RECEIVER_ENCRYPTION_KEY:-$$(cat .dev-receiver-key)}" \
		ECHO__ROLES="$${ECHO__ROLES:-server,ingestion,scheduler,dispatcher,maintenance,status}" \
		go run $(COMMAND) \
		--listen-address="127.0.0.1:$(ECHO_ASSIGNED_PORT)" \
		--ingestion-listen-address="127.0.0.1:$(ECHO_INGESTION_ASSIGNED_PORT)" \
		--ingestion-public-url="$(INGESTION_PUBLIC_URL)" \
		--status-listen-address="127.0.0.1:$(ECHO_STATUS_ASSIGNED_PORT)" \
		--status-public-url="$(STATUS_PUBLIC_URL)" \
		--management-listen-address="127.0.0.1:$(ECHO_MANAGEMENT_ASSIGNED_PORT)" \
		--public-url="$(PUBLIC_URL)" \
		--log-format=text \
		--access-log \
		--debug \
		--metrics \
		--database-url="postgres://echo:echo@127.0.0.1:$(DB_ASSIGNED_PORT)/echo?sslmode=disable" \
		--setup-token="$(SETUP_TOKEN)" \
		--system-dashboard="true" \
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

# Build the local source once and run one container per runtime role.
.PHONY: dev-build-distributed
dev-build-distributed: postgres ## Build the shared local Docker image.
	@$(DEV_COMPOSE) build echo-server

.PHONY: serve-distributed
serve-distributed: dev-build-distributed ## Run distributed Echo in the foreground without opening the browser.
	@$(DISTRIBUTED_UP)

.PHONY: run-distributed
run-distributed: dev-build-distributed $(OPEN_BROWSER) ## Run distributed Echo in the foreground and open the browser.
	@( \
		for attempt in $$(seq 1 60); do \
			if curl --fail --silent --max-time 1 --output /dev/null "http://127.0.0.1:$(ECHO_MANAGEMENT_ASSIGNED_PORT)/readyz"; then \
				exec $(OPEN_BROWSER) "$(PUBLIC_URL)/"; \
			fi; \
			sleep 1; \
		done; \
		echo "Echo server did not become ready; inspect the role logs above." >&2; \
	) & \
	browser_pid=$$!; \
	trap 'kill "$$browser_pid" 2>/dev/null || true' EXIT; \
	trap 'exit 130' INT; \
	trap 'exit 143' TERM; \
	$(DISTRIBUTED_UP)

# Local seeds use the same database, encryption key and ports as make run.
DEMO_STATE := $(CURDIR)/bin/.demo/stack.json
SEED_PROFILE ?= demo
SEED_RANDOM_SEED ?= 1
SEED_REFERENCE_TIME ?=
export SEED_PROFILE SEED_RANDOM_SEED SEED_REFERENCE_TIME
DEMO_RECEIVER_URL ?=
export DEMO_RECEIVER_URL

.PHONY: seed
seed: postgres ## Populate the regular local development database with examples.
	@DEMO_POSTGRES_PORT="$(DB_ASSIGNED_PORT)" \
		DEMO_MANAGEMENT_PORT="$(ECHO_MANAGEMENT_ASSIGNED_PORT)" \
		DEMO_ENCRYPTION_KEY="$${ECHO__RECEIVER_ENCRYPTION_KEY:-$$(cat .dev-receiver-key)}" \
		go run ./test/seed/cmd

.PHONY: seed-isolated
seed-isolated: ## Start and seed a separate disposable Echo demo.
	@test ! -e "$(CURDIR)/bin/.demo/stack.env" || { echo "Legacy demo exists; use make seed-down first." >&2; exit 1; }
	@go run ./test/stack/cmd demo-up --state "$(DEMO_STATE)"

.PHONY: seed-down
seed-down: ## Remove only a seed-isolated demo, never the regular development database.
	@go run ./test/stack/cmd demo-down --state "$(DEMO_STATE)"
	@sh test/seed/legacy-down.sh "$(CURDIR)/bin/.demo/stack.env"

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
test: test-backend test-frontend test-benchmark-runner ## Run Go, frontend and benchmark runner tests.

.PHONY: test-backend
test-backend: vet ## Run backend unit tests.
	go test -covermode=atomic -count=1 -parallel=4 -timeout=5m $(GO_PACKAGES)

.PHONY: test-reliability
test-reliability: frontend ## Run race-enabled tests against an isolated PostgreSQL database.
	go run ./test/reliability/cmd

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
	go run ./test/reliability/cmd --coverage $(GO_PACKAGES)
	go tool cover -html=coverage.out

include test/benchmark/benchmark.mk

##@ Assets

.PHONY: screenshots
screenshots: playwright typecheck-playwright ## Generate documentation screenshots against an isolated Echo stack.
	$(NPM) --prefix test/e2e run screenshots

.PHONY: playwright
playwright: $(PLAYWRIGHT_NODE_DEPS) ## Install Playwright Chromium.
	$(NPM) --prefix test/e2e run install:browser

.PHONY: test-e2e
test-e2e: playwright typecheck-playwright ## Run browser integration tests (E2E_ARGS for filters and options).
	$(NPM) --prefix test/e2e run test:e2e -- $(E2E_ARGS)

.PHONY: test-e2e-auth
test-e2e-auth: playwright typecheck-playwright ## Run trusted-proxy and Keycloak OIDC browser integration tests.
	$(NPM) --prefix test/e2e run test:e2e -- proxy-auth.spec.ts oidc-auth.spec.ts $(E2E_ARGS)

.PHONY: test-e2e-ui
test-e2e-ui: playwright typecheck-playwright ## Open the interactive Playwright test runner.
	$(NPM) --prefix test/e2e run test:e2e:ui -- $(E2E_ARGS)

##@ Frontend

$(WEB_NODE_DEPS): web/package.json web/package-lock.json
	$(NPM) --prefix web ci --include=dev
	@touch "$@"

$(PLAYWRIGHT_NODE_DEPS): test/e2e/package.json test/e2e/package-lock.json
	$(NPM) --prefix test/e2e ci --include=dev
	@touch "$@"

.PHONY: node-deps
node-deps: $(WEB_NODE_DEPS) $(PLAYWRIGHT_NODE_DEPS) ## Install pinned frontend and Playwright dependencies.

# Rebuild if a generated asset is missing, even when the stamp still exists.
ifneq ($(words $(wildcard $(FRONTEND_BUNDLE))),$(words $(FRONTEND_BUNDLE)))
.PHONY: frontend-missing
$(FRONTEND_STAMP): frontend-missing
endif

# The source directories are prerequisites too, so deleting a file invalidates the stamp.
$(FRONTEND_STAMP): $(WEB_NODE_DEPS) $(FRONTEND_SOURCES) web/package.json web/tsconfig.json Makefile
	$(NPM) --prefix web run build
	@touch "$@"

.PHONY: frontend
frontend: $(FRONTEND_STAMP) ## Type-check and bundle the embedded frontend when changed.

.PHONY: frontend-watch
frontend-watch: $(WEB_NODE_DEPS) ## Rebuild frontend assets as TypeScript changes (restart Go to re-embed).
	$(NPM) --prefix web run watch

.PHONY: typecheck
typecheck: $(WEB_NODE_DEPS) typecheck-playwright ## Check frontend and Playwright TypeScript.
	$(NPM) --prefix web run typecheck

.PHONY: typecheck-playwright
typecheck-playwright: $(PLAYWRIGHT_NODE_DEPS) ## Type-check the browser test code.
	$(NPM) --prefix test/e2e run typecheck

.PHONY: web
web: frontend ## Build embedded frontend assets.

.PHONY: check-web
check-web: test-frontend ## Check frontend TypeScript and bundle.

##@ Formatting

.PHONY: fmt
fmt: fmt-go fmt-web fmt-templates ## Format authored source.

.PHONY: fmt-go
fmt-go: ## Format Go code.
	go fmt $(GO_PACKAGES)

.PHONY: fmt-web
fmt-web: ## Format CSS and TypeScript source.
	$(NPX) prettier --write "web/static/css/*.css" "web/src/**/*.ts" "test/e2e/**/*.ts"

.PHONY: fmt-templates
fmt-templates: djlint ## Format Go HTML templates.
	$(DJLINT) web/templates --reformat --warn

.PHONY: check-templates
check-templates: djlint ## Check Go HTML template formatting.
	$(DJLINT) web/templates --check

.PHONY: modernize
modernize: frontend ## Preview Go modernization opportunities.
	go fix -diff $(GO_PACKAGES)

.PHONY: modernize-fix
modernize-fix: frontend ## Apply Go modernization fixes.
	go fix $(GO_PACKAGES)

##@ Linting

.PHONY: lint
lint: lint-go check-web check-templates ## Run all linters.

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

.PHONY: djlint
djlint: ## Install the pinned template formatter with Python 3.11 or newer.
ifeq ($(origin DJLINT),file)
	@if [ "$$($(DJLINT) --version 2>/dev/null)" != "djlint, version $(DJLINT_VERSION)" ]; then \
		$(PYTHON) -m venv "$(DJLINT_VENV)" && \
		"$(DJLINT_VENV)/bin/python" -m pip install --disable-pip-version-check "djlint==$(DJLINT_VERSION)"; \
	fi
endif

.PHONY: golangci-lint
golangci-lint: $(GO_INSTALL_TOOL) ## Download golangci-lint locally if necessary.
	@$(GO_INSTALL_TOOL) \
		--target "$(GOLANGCI_LINT)" \
		--package github.com/golangci/golangci-lint/v2/cmd/golangci-lint \
		--tool-version "$(GOLANGCI_LINT_VERSION)"

.PHONY: baseline-merge baseline-cleanup baseline
baseline-merge: ## Generate and verify a PostgreSQL baseline.
	python3 scripts/baseline.py merge --migrations internal/postgres/migrations --output-dir build/baseline

baseline-cleanup: ## Install the verified PostgreSQL baseline.
	python3 scripts/baseline.py cleanup --migrations internal/postgres/migrations --generated-dir build/baseline

baseline: baseline-merge ## Generate and install a PostgreSQL baseline.
	$(MAKE) baseline-cleanup
