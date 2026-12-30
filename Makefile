.DEFAULT_GOAL := build

GO ?= $(or $(wildcard $(HOME)/.local/share/mise/installs/go/1.27/bin/go),go)
unexport GOROOT

export GOWORK := $(CURDIR)/go.work
ifeq ($(OFFLINE),1)
export GOPROXY := off
export GOSUMDB := off
export pnpm_config_offline := true
export npm_config_offline := true
endif

projects := airedale-web airedale-cli ui airedale-client
client := --filter @airedale/airedale-client
ts := $(foreach project,$(projects),--filter @airedale/$(project)) --fail-if-no-match
single := $(addprefix build-,$(projects))
services := airedale dbcheck webhook-receiver
runtimes := agent-runtime agent-bridge repair-runner
modules := $(addprefix services/,$(services)) $(addprefix runtimes/,$(runtimes))
go_tests := $(addprefix test-,$(services) $(runtimes))
api_builds := build-airedale build-airedale-admin build-airedale-worker
go_builds := $(api_builds) build-webhook-receiver build-dbcheck build-agent-bridge build-repair-runner

.PHONY: bootstrap build build-ts $(single) $(go_builds) generate check-generated \
        check-boundaries check-corgi-sdk lint test test-build test-contracts $(go_tests) verify

bootstrap:
	@node -e 'if (!/^26\.15\./.test(process.versions.node)) throw Error("需要 Node 26.15.x")'
	@test "$$(pnpm --version)" = 12.31.0 || { echo '需要 pnpm 12.31.0'; exit 1; }
	pnpm install --frozen-lockfile $(if $(filter 1,$(OFFLINE)),--offline)
	@set -e; for module in $(modules); do \
		$(GO) -C "$$module" list -deps -test ./... >/dev/null; \
	done

build: build-ts $(go_builds)

build-ts: check-boundaries
	pnpm $(ts) run build

$(single): build-%:
	pnpm --filter '@airedale/$*...' --fail-if-no-match run build

$(api_builds): build-%:
	$(GO) -C services/airedale build -o dist/$* ./cmd/$*

build-dbcheck:
	$(GO) -C services/dbcheck build -o dist/dbcheck ./cmd/dbcheck

build-webhook-receiver:
	$(GO) -C services/webhook-receiver build -o dist/receiver ./cmd/receiver

build-agent-bridge build-repair-runner: build-%:
	$(GO) -C runtimes/$* build -o dist/$* .

generate:
	pnpm $(client) --fail-if-no-match run generate

check-generated:
	pnpm $(client) --fail-if-no-match run check:generated

check-boundaries:
	GO="$(GO)" node scripts/build/check-boundaries.mjs

check-corgi-sdk:
	GO="$(GO)" node scripts/build/check-sdk.mjs

lint: check-boundaries
	pnpm $(ts) run typecheck

$(addprefix test-,$(services)): test-%:
	$(GO) -C services/$* test ./...

$(addprefix test-,$(runtimes)): test-%:
	$(GO) -C runtimes/$* test ./...

test-build:
	GO="$(GO)" node --test scripts/build/*.test.mjs

test-contracts:
	node contracts/verify.cjs

test: test-contracts test-build $(go_tests)
	pnpm $(ts) --if-present run test

verify: lint check-generated check-corgi-sdk test

local_up := up-airedale up-dmz
RELEASE_DIR ?= dist/v1/$(shell git rev-parse HEAD)/linux-arm64

.PHONY: $(local_up)
$(local_up): export LOCAL_RELEASE_DIR = $(RELEASE_DIR)
$(local_up): up-%:
	@set -e; run_id=$$(scripts/release/local.sh new "$*" "$$LOCAL_RELEASE_DIR"); \
		printf 'Run ID=%s\n' "$$run_id"; \
		scripts/release/local.sh up "$$run_id"

.PHONY: doctor
doctor: export DOCTOR_RUN_ID = $(RUN_ID)
doctor:
	@python3 -IB scripts/ops/doctor.py "$$DOCTOR_RUN_ID"
