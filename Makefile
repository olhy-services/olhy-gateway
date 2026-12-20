SHELL := /bin/bash

BIN_DIR := bin
GATEWAY := $(BIN_DIR)/olhy-gateway
CTL := $(BIN_DIR)/olhyctl
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo 0.1.0)
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
BUILD_DATE ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w \
	-X github.com/olhy-services/olhy-gateway/internal/version.Version=$(VERSION) \
	-X github.com/olhy-services/olhy-gateway/internal/version.Commit=$(COMMIT) \
	-X github.com/olhy-services/olhy-gateway/internal/version.BuildDate=$(BUILD_DATE)

.PHONY: all build build-fips gateway ctl run check fmt vet test test-race tidy docker snapshot release-check release up down logs clean

all: build

build: gateway ctl

gateway:
	@mkdir -p $(BIN_DIR)
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(GATEWAY) ./cmd/gateway

ctl:
	@mkdir -p $(BIN_DIR)
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o $(CTL) ./cmd/olhyctl

# Builds with Go's FIPS 140-3 cryptographic module (validated runtime builds).
build-fips:
	@mkdir -p $(BIN_DIR)
	GOFIPS140=latest CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(GATEWAY)-fips ./cmd/gateway
	GOFIPS140=latest CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o $(CTL)-fips ./cmd/olhyctl

run:
	go run ./cmd/gateway -config config/gateway.yaml -log-format text

check: fmt vet test

fmt:
	gofmt -l -w .

vet:
	go vet ./...

test:
	go test ./...

test-race:
	go test -race ./...

tidy:
	go mod tidy

docker:
	docker build -t olhy-gateway:$(VERSION) .

snapshot:
	goreleaser release --snapshot --clean

release-check:
	goreleaser check

release:
	goreleaser release --clean

up:
	@test -n "$$OLHY_ADMIN_TOKEN" || (echo "defina OLHY_ADMIN_TOKEN (ao menos 32 bytes aleatorios)" && exit 1)
	docker compose up --build -d

down:
	docker compose down

logs:
	docker compose logs -f gateway

clean:
	rm -rf $(BIN_DIR) dist
