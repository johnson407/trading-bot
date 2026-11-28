# The host has no Go toolchain: every target runs through the official Docker
# image. Keep GO_VERSION in sync with the Dockerfile build stage.
GO_VERSION ?= 1.24
GO_IMAGE ?= golang:$(GO_VERSION)-alpine
# Mount the repository root, not only engine/: the golden parity tests read the
# committed fixtures under tests/golden/engine.
REPO_ROOT := $(abspath $(CURDIR)/..)
DOCKER_NETWORK ?=
DOCKER_NETWORK_FLAG := $(if $(DOCKER_NETWORK),--network $(DOCKER_NETWORK),)
DOCKER_RUN = docker run --rm $(DOCKER_NETWORK_FLAG) -v "$(REPO_ROOT):/src" -w /src/engine -e GOCACHE=/tmp/go-cache -e GOMODCACHE=/tmp/go-mod -e RUNTIME_TEST_DSN $(GO_IMAGE)

.PHONY: test fmt vet build tidy bench parity

## test: required gate for every Go phase; exits non-zero on failure.
test:
	$(DOCKER_RUN) go test ./...

## vet: run go vet in the same pinned toolchain.
vet:
	$(DOCKER_RUN) go vet ./...

## fmt: print files that need gofmt.
fmt:
	$(DOCKER_RUN) gofmt -l .

## tidy: refresh go.mod and go.sum after dependency changes.
tidy:
	$(DOCKER_RUN) go mod tidy

## build: build the runtime image used by the local Compose engine service.
build:
	docker build -t trading-bot-engine .

## bench: run engine benchmarks; PostgreSQL-backed cases need RUNTIME_TEST_DSN.
bench:
	$(DOCKER_RUN) go test -run '^$$' -bench . -benchmem ./...

## parity: run the parity suite; the DB-backed paper-tick case needs RUNTIME_TEST_DSN.
parity:
	@test -n "$$RUNTIME_TEST_DSN" || { echo "RUNTIME_TEST_DSN is required for make parity"; exit 1; }
	$(DOCKER_RUN) go test ./... -run Parity -count=1
