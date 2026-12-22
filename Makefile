.DEFAULT_GOAL := build

GO ?= $(or $(wildcard $(HOME)/.local/share/mise/installs/go/1.27/bin/go),go)
unexport GOROOT

projects := airedale-web collie-web airedale-cli collie-cli ui airedale-client collie-client
clients := --filter @airedale/airedale-client --filter @airedale/collie-client
single := $(addprefix build-,$(projects))
go_modules := dbcheck airedale collie webhook-receiver
go_tests := $(addprefix test-,$(go_modules))
collie_commands := collie-admin collie-bridge-api collie-inspect collie-management collie-native collie-repair collie-worker
collie_builds := $(addprefix build-,$(collie_commands))
probe_builds := build-airedale-dbprobe build-collie-dbprobe build-webhook-receiver-dbprobe
service_builds := build-airedale build-webhook-receiver build-dbcheck build-collie-vault \
                  $(collie_builds) $(probe_builds)
runtimes := agent-runtime agent-bridge repair-runner
runtime_builds := $(addprefix build-,$(runtimes))
runtime_tests := $(addprefix test-,$(runtimes))
SERVICE ?= all
R2_PROJECT ?= dev

.PHONY: $(runtime_builds) $(runtime_tests) test-r6-contracts test-contracts
.PHONY: bootstrap build build-ts $(service_builds) $(single) generate \
        check-generated check-boundaries lint test $(go_tests) verify db-init db-manifest

bootstrap_modules := $(addprefix services/,$(go_modules)) $(addprefix runtimes/,$(runtimes))

bootstrap:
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

build: build-ts $(service_builds) $(runtime_builds)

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
	pnpm $(clients) --fail-if-no-match run generate

check-generated:
	pnpm $(clients) --fail-if-no-match run check:generated

check-boundaries:
	node scripts/build/check-boundaries.mjs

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

verify: lint
	$(MAKE) check-generated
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
	python3 -B contracts/agents/check-sdk.py
	GOWORK=off GOPROXY=off $(GO) -C contracts/agents/corgi/sdks/go test ./...
	GOWORK=off GOPROXY=off $(GO) -C services/collie build github.com/whippet/corgi/sdks/go

.PHONY: check-ai01
check-ai01: check-corgi-sdk
	GOPROXY=off $(GO) -C contracts/agents/routing test ./...
	node contracts/verify.cjs
