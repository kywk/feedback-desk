.DEFAULT_GOAL := build

GO ?= $(or $(wildcard $(HOME)/.local/share/mise/installs/go/1.27/bin/go),go)
unexport GOROOT

projects := airedale-web collie-web airedale-cli collie-cli ui airedale-client collie-client
client := --filter @airedale/airedale-client
unified_ts := $(client) --filter @airedale/ui --filter @airedale/airedale-web --filter @airedale/airedale-cli
single := $(addprefix build-,$(projects))
go_modules := dbcheck airedale collie webhook-receiver
go_tests := $(addprefix test-,$(go_modules))
collie_commands := collie-admin collie-bridge-api collie-inspect collie-management collie-native collie-repair collie-worker
collie_builds := $(addprefix build-,$(collie_commands))
probe_builds := build-airedale-dbprobe build-collie-dbprobe build-webhook-receiver-dbprobe
service_builds := build-airedale build-webhook-receiver build-dbcheck build-collie-vault \
                  $(collie_builds) $(probe_builds)
runtimes := agent-runtime agent-bridge repair-runner
unified_modules := services/airedale services/dbcheck services/webhook-receiver $(addprefix runtimes/,$(runtimes))
unified_go := $(addsuffix /...,$(addprefix ./,$(unified_modules)))
runtime_builds := $(addprefix build-,$(runtimes))
runtime_tests := $(addprefix test-,$(runtimes))
SERVICE ?= all
R2_PROJECT ?= dev

.PHONY: $(runtime_builds) $(runtime_tests) test-r6-contracts test-contracts
.PHONY: bootstrap build build-ts $(service_builds) $(single) generate \
        check-generated check-boundaries lint test $(go_tests) verify db-init db-manifest

.PHONY: bootstrap-legacy
bootstrap: bootstrap_modules := $(unified_modules)
bootstrap-legacy: bootstrap_modules := $(unified_modules) services/collie
bootstrap bootstrap-legacy:
	@node -e 'if (!/^26\.15\./.test(process.versions.node)) throw Error("需要 Node 26.15.x")'
	@test "$$(pnpm --version)" = 12.30.1 || { echo '需要 pnpm 12.30.1'; exit 1; }
	pnpm install --frozen-lockfile $(if $(filter 1,$(OFFLINE)),--offline)
ifeq ($(OFFLINE),1)
	@set -e; for module in $(bootstrap_modules); do \
		GOPROXY=off $(GO) -C "$$module" list -deps -test ./... >/dev/null; \
	done
else
	@set -e; for module in $(bootstrap_modules); do $(GO) -C "$$module" mod download; done
endif

# U1 compiles the current Go packages without publishing pre-migration commands.
.PHONY: build-unified verify-unified test-build build-legacy verify-legacy check-legacy-generated
build: build-unified
verify: verify-unified

bootstrap build-unified verify-unified: export GOWORK := $(CURDIR)/go.unified.work
build-unified: check-boundaries
	pnpm $(unified_ts) --fail-if-no-match run build
	$(GO) build $(unified_go)

verify-unified: check-boundaries check-generated test-contracts test-build
	pnpm $(unified_ts) --fail-if-no-match run typecheck
	$(GO) test $(unified_go)
	pnpm $(unified_ts) --fail-if-no-match --if-present run test

test-build:
	node --test scripts/build/*.test.mjs

# Dual-site regression only. Keep the historical workspace and frozen clients.
build-legacy: build-ts $(service_builds) $(runtime_builds)

check-legacy-generated: check-generated
	pnpm --filter @airedale/collie-client --fail-if-no-match run check:generated

build-ts: check-boundaries
	pnpm -r run build

# Include workspace dependencies in topological order for a clean first build.
$(single): build-%:
	pnpm --filter '@airedale/$*...' --fail-if-no-match run build

build-airedale build-dbcheck: build-%:
	$(GO) -C services/$* build -o dist/$* ./cmd/$*

build-webhook-receiver:
	$(GO) -C services/webhook-receiver build -o dist/receiver ./cmd/receiver

$(collie_builds): build-%:
	$(GO) -C services/collie build -o dist/$* ./cmd/$*

build-collie-vault:
	$(GO) -C services/collie build -o dist/vault ./internal/secrets/cmd/vault

$(probe_builds): build-%-dbprobe:
	$(GO) -C services/$* build -o dist/dbprobe ./cmd/dbprobe

build-agent-runtime:
	$(GO) -C runtimes/agent-runtime build -o dist/agent-runtime.a .

build-agent-bridge build-repair-runner: build-%:
	$(GO) -C runtimes/$* build -o dist/$* .

generate:
	pnpm $(client) --fail-if-no-match run generate

check-generated:
	pnpm $(client) --fail-if-no-match run check:generated

check-boundaries:
	GO="$(GO)" node scripts/build/check-boundaries.mjs

lint: check-boundaries
	pnpm -r run typecheck

$(go_tests): test-%:
	$(GO) -C services/$* test ./...

$(runtime_tests): test-%:
	$(GO) -C runtimes/$* test ./...

test-r6-contracts:
	node contracts/agents/verify-r6.cjs

test-contracts:
	node contracts/verify.cjs

test: test-contracts $(runtime_tests) $(go_tests)
	pnpm -r --if-present run test

db-init:
	GO="$(GO)" R2_PROJECT="$(R2_PROJECT)" bash scripts/r2/db-init.sh init "$(SERVICE)"

db-manifest:
	GO="$(GO)" bash scripts/r2/db-init.sh snapshot "$(SERVICE)"

verify-legacy: lint
	$(MAKE) check-legacy-generated
	$(MAKE) test

.PHONY: e2e e2e-r3
e2e: e2e-r3

e2e-r3:
	@node -e 'if (!/^26\.15\./.test(process.versions.node)) throw Error("需要 Node 26.15.x")'
	npm_config_offline=true $(MAKE) build-airedale-cli
	GO="$(GO)" bash tests/e2e/r3.sh

local_up := up-airedale up-collie up-dmz up-all
RELEASE_DIR ?= dist/v1/$(shell git rev-parse HEAD)/linux-arm64

.PHONY: $(local_up)
$(local_up): export LOCAL_RELEASE_DIR = $(RELEASE_DIR)
$(local_up): up-%:
	@set -e; run_id=$$(scripts/release/local.sh new "$*" "$$LOCAL_RELEASE_DIR"); \
		printf 'Run ID=%s\n' "$$run_id"; \
		scripts/release/local.sh up "$$run_id"

.PHONY: doctor
doctor: export DOCTOR_RUN_ID = $(RUN_ID)
doctor: export DOCTOR_HEALTH = $(COLLIE_HEALTH)
doctor: export DOCTOR_ORG = $(COLLIE_ORG_ID)
doctor: export DOCTOR_WORKSPACE = $(COLLIE_WORKSPACE_ID)
doctor:
	@python3 -IB scripts/ops/doctor.py "$$DOCTOR_RUN_ID" "$$DOCTOR_HEALTH" "$$DOCTOR_ORG" "$$DOCTOR_WORKSPACE"

.PHONY: check-corgi-sdk
check-corgi-sdk:
	python3 -B contracts/agents/check-sdk.py "$(GO)"
	GOWORK=off GOPROXY=off $(GO) -C services/collie build github.com/kywk/rudy/corgi github.com/kywk/corgi/sdks/go

.PHONY: check-ai01
check-ai01: check-corgi-sdk
	GOPROXY=off $(GO) -C contracts/agents/routing test ./...
	node contracts/verify.cjs
