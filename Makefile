SHELL := /bin/bash
.DEFAULT_GOAL := build

ROOT := $(CURDIR)
TOOLS_DIR := $(ROOT)/.tools
BIN_DIR := $(TOOLS_DIR)/bin
CARGO_TOOLS_DIR := $(TOOLS_DIR)/cargo
CARGO_BIN_DIR := $(CARGO_TOOLS_DIR)/bin
NODE_DIR := $(ROOT)/tools/ts
NODE_BIN_DIR := $(NODE_DIR)/node_modules/.bin
DIST_DIR := $(ROOT)/dist/native

export PATH := $(BIN_DIR):$(CARGO_BIN_DIR):$(NODE_BIN_DIR):$(PATH)
export GOBIN := $(BIN_DIR)

# Pinned tool versions (kept in sync with docs/development/native-backend-build.md).
PROTOC_GEN_CONNECT_GO_VERSION := v1.21.1
BUF_VERSION := v1.76.0
PROTOC_GEN_GO_VERSION := v1.36.12
PROTOC_GEN_GO_GRPC_VERSION := v1.6.2
SQLC_VERSION := v1.31.1
GOLANGCI_LINT_VERSION := v2.16.0
PROTOC_GEN_PROST_VERSION := 0.5.0
PROTOC_GEN_TONIC_VERSION := 0.5.0

.PHONY: bootstrap gen proto-gen sqlc gen-check lint lint-go lint-rust lint-proto lint-sql \
	build build-go build-rust typecheck-ts clean

bootstrap:
	mkdir -p $(BIN_DIR) $(CARGO_TOOLS_DIR)
	go install github.com/bufbuild/buf/cmd/buf@$(BUF_VERSION)
	go install google.golang.org/protobuf/cmd/protoc-gen-go@$(PROTOC_GEN_GO_VERSION)
	go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@$(PROTOC_GEN_GO_GRPC_VERSION)
	go install connectrpc.com/connect/cmd/protoc-gen-connect-go@$(PROTOC_GEN_CONNECT_GO_VERSION)
	go install github.com/sqlc-dev/sqlc/cmd/sqlc@$(SQLC_VERSION)
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
	cargo install --locked --root $(CARGO_TOOLS_DIR) --version $(PROTOC_GEN_PROST_VERSION) protoc-gen-prost
	cargo install --locked --root $(CARGO_TOOLS_DIR) --version $(PROTOC_GEN_TONIC_VERSION) protoc-gen-tonic
	npm install --prefix $(NODE_DIR) --no-audit --no-fund
	go mod download

proto-gen:
	cd proto && buf generate

sqlc:
	sqlc generate

gen: proto-gen sqlc

gen-check: gen
	@git diff --exit-code -- gen internal/domain/identity/store || \
		(echo "generated code is out of date; run 'make gen' and commit the result" && exit 1)
	@test -z "$$(git status --porcelain -- gen internal/domain/identity/store)" || \
		(echo "generated code has untracked files; run 'make gen' and commit the result" && exit 1)

lint: lint-go lint-rust lint-proto lint-sql

lint-go:
	golangci-lint run ./...

lint-rust:
	cd workers && cargo fmt --all -- --check
	cd workers && cargo clippy --workspace --all-targets -- -D warnings

lint-proto:
	cd proto && buf lint
	cd proto && buf breaking --against buf.baseline.bin

lint-sql:
	sqlc compile
	sqlc vet
	sqlc diff

typecheck-ts:
	tsc -p $(NODE_DIR)/tsconfig.json

build: build-go build-rust typecheck-ts

build-go:
	mkdir -p $(DIST_DIR)
	go build ./...
	go build -o $(DIST_DIR)/lobe-core ./cmd/lobe-core
	go build -o $(DIST_DIR)/lobe-gateway ./cmd/lobe-gateway

build-rust:
	cd workers && cargo build --workspace

clean:
	rm -rf $(DIST_DIR) workers/target
