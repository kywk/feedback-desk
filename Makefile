.DEFAULT_GOAL := build

GO ?= $(or $(wildcard $(HOME)/.local/share/mise/installs/go/1.27/bin/go),go)
unexport GOROOT

projects := airedale-web collie-web airedale-cli collie-cli ui airedale-client collie-client
clients := --filter @airedale/airedale-client --filter @airedale/collie-client
single := $(addprefix build-,$(projects))

.PHONY: bootstrap build build-ts build-collie build-legacy $(single) generate \
        check-generated check-boundaries lint test test-collie verify

bootstrap:
	@node -e 'if (!/^22\.23\./.test(process.versions.node)) throw Error("需要 Node 22.23.x")'
	@test "$$(pnpm --version)" = 11.25.0 || { echo '需要 pnpm 11.25.0'; exit 1; }
	pnpm install --frozen-lockfile
	$(GO) -C services/collie mod download

build: build-ts build-collie build-legacy

build-ts: check-boundaries
	pnpm -r run build

# Include workspace dependencies in topological order for a clean first build.
$(single): build-%:
	pnpm --filter '@airedale/$*...' --fail-if-no-match run build

build-collie:
	$(GO) -C services/collie build -o dist/collie ./cmd/collie

build-legacy:
	pnpm run build

generate:
	pnpm $(clients) --fail-if-no-match run generate

check-generated:
	pnpm $(clients) --fail-if-no-match run check:generated

check-boundaries:
	node scripts/build/check-boundaries.mjs

lint: check-boundaries
	pnpm -r run typecheck
	pnpm run typecheck

test-collie:
	$(GO) -C services/collie test ./...

test: test-collie
	pnpm -r --if-present run test
	pnpm test

verify: lint
	node contracts/verify.cjs
	$(MAKE) check-generated
	$(MAKE) test
