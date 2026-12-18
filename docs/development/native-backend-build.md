# Native Backend (Go + Rust) Build and Tooling Guide

This repository's native backend lives alongside the frozen Node server and is
developed on branch `refactor/native-backend` (baseline `5270b46b30a`). It is
described in [native-backend-migration-spec.md](./native-backend-migration-spec.md).

## Module identity

- Go module path: **`github.com/hardy-one/lobehub-native`**
- Go source root: repo root (`go.mod`), binaries in `cmd/lobe-core` and `cmd/lobe-gateway`
- Rust workspace: `workers/Cargo.toml` with seven member crates under `workers/crates/`
- Generated code directories (never edit by hand): `gen/go/`, `gen/rust/`, `gen/ts/`
- sqlc generated code (never edit by hand): `internal/domain/identity/store/` (Layer 0 placeholder; later domain stores follow the same pattern)

## Pinned toolchain

`make bootstrap` installs all missing tools into repo-local, git-ignored
directories (`.tools/bin`, `.tools/cargo/bin`, `tools/ts/node_modules`); nothing
is installed globally.

| Tool | Version | Installed by |
| :--- | :--- | :--- |
| Go | `go1.26.11` locally; `go.mod` requires `go 1.26.0` (spec minimum: 1.24) | system |
| Rust / Cargo | `1.99.1` locally (with `rustfmt`, `clippy`) | system |
| Node.js / npm | Node 24 locally; CI uses Node 22 | system |
| buf | `v1.76.0` | `go install` |
| protoc-gen-go | `v1.36.12` | `go install` |
| protoc-gen-go-grpc | `v1.6.2` | `go install` |
| protoc-gen-connect-go | `v1.21.1` | `go install` |
| sqlc | `v1.31.1` | `go install` |
| golangci-lint | `v2.16.0` | `go install` |
| protoc-gen-prost | `0.5.0` | `cargo install` |
| protoc-gen-tonic | `0.5.0` | `cargo install` |
| protoc-gen-es | `1.10.1` | `npm install` via `tools/ts/package.json` |
| protoc-gen-connect-es | `1.7.0` | `npm install` via `tools/ts/package.json` |
| @bufbuild/protobuf | `1.10.1` | `npm install` |
| @connectrpc/connect | `1.7.0` | `npm install` |
| TypeScript | `5.9.3` | `npm install` |
| prost / prost-types / tonic | `0.14` (locked in `workers/Cargo.lock`) | Cargo |
| google.golang.org/grpc | `v1.86.0` (locked in `go.sum`) | Go modules |
| google.golang.org/protobuf | `v1.36.12` | Go modules |
| connectrpc.com/connect | `v1.21.1` (locked in `go.sum`) | Go modules |

## Commands

```bash
make bootstrap    # install pinned Go/Rust/npm toolchain into .tools/ and tools/ts/node_modules
make gen          # buf generate (gen/go with ConnectRPC stubs, gen/rust, gen/ts) + sqlc generate
make gen-check    # run make gen and fail if generated dirs differ from git
make sqlc         # sqlc generate
make lint         # golangci-lint (depguard) + cargo fmt/clippy + buf lint/breaking + sqlc compile/vet/diff
make build        # go build (packages + lobe-core/lobe-gateway) + cargo build workspace + tsc on gen/ts
make clean        # remove dist/native and workers/target
scripts/verify-depguard.sh  # create temporary violating files, assert depguard rejects them, clean up
```

`make` puts `.tools/bin`, `.tools/cargo/bin`, and `tools/ts/node_modules/.bin`
on `PATH` automatically; binaries land in `dist/native/` (git-ignored).

## Static gates

- **depguard** (`.golangci.yml`, golangci-lint v2 config):
  - `internal/domain/*/core/**` denies `pgx`, `redis`, `net/http`, `database/sql`,
    `river`, and every `internal/domain/*/store` package.
  - For each bounded context `A`, `internal/domain/A/**` denies
    `internal/domain/B/{store,app,api}` for every `B != A`; cross-domain imports
    may only use the top-level `internal/domain/B` (`ports.go`) package.
  - `internal/domain/**` denies raw Redis clients (`github.com/redis/go-redis`,
    `github.com/go-redis/redis`) and must go through `internal/platform/redis/<domain>`.
- **buf**: `buf lint` (STANDARD, except `PACKAGE_VERSION_SUFFIX` — see deviations)
  and `buf breaking --against buf.baseline.bin`. The committed baseline image
  `proto/buf.baseline.bin` records the Layer 0 contract; regenerate it only for
  an intentional, versioned breaking change:
  `cd proto && buf build -o buf.baseline.bin`.
- **sqlc**: `sqlc compile`, `sqlc vet`, `sqlc diff` (the v1.31 CLI replaces the
  spec's `sqlc generate --check` with `sqlc diff`).
- **Rust**: `cargo fmt --all -- --check` and
  `cargo clippy --workspace --all-targets -- -D warnings`.
- **TypeScript**: generated `gen/ts/**` is type-checked by `tsc -p tools/ts/tsconfig.json`
  (part of `make build`).

## Layer 0 decisions / deviations from spec

1. Go module path is `github.com/hardy-one/lobehub-native`.
2. `go.mod` target is `go 1.26.0` because the pinned `google.golang.org/grpc
   v1.86.0` requires Go 1.26; the local toolchain is `go1.26.11` (spec minimum
   is 1.24).
3. Proto packages follow the spec's `lobehub.v1.<context>` naming and
   `proto/lobehub/v1/<context>/` layout, so buf's `PACKAGE_VERSION_SUFFIX`
   lint rule is explicitly excepted; `PACKAGE_DIRECTORY_MATCH` still passes.
4. Codegen plugins are installed locally and invoked as local buf plugins
   (no remote BSR plugins), pinned to the versions above.
5. TypeScript codegen uses the protobuf-es v1 / connect-es v1 stack
   (`protoc-gen-es 1.10.1` + `protoc-gen-connect-es 1.7.0`) because
   `protoc-gen-connect-es` currently publishes 1.7.0 as latest and requires
   protobuf-es `^1.10.0`; upgrade to v2 can happen when the plugin chain supports it.
6. `gen/ts` contains `common_pb.ts` and per-domain `*_connect.ts` placeholders;
   empty services emit no message files. `gen/go` includes protobuf, gRPC and
   ConnectRPC stubs via the locally pinned `protoc-gen-connect-go v1.21.1`
   (`connectrpc.com/connect v1.21.1` in `go.mod`); ConnectRPC stubs are
   generated for every proto service alongside Go/gRPC.
7. `db/schema.sql` and `db/queries/identity/probe.sql` are Layer 0 placeholders
   so `make sqlc` works before N-0.4 lands the full schema snapshot.
8. buf breaking baseline is a committed descriptor image `proto/buf.baseline.bin`
   (instead of comparing against an upstream git ref that has no `proto/` tree).
9. `make gen-check` verifies generated output via `git diff` + `git status` over
   `gen/` and `internal/domain/identity/store/`; sqlc CLI v1.31 uses `sqlc diff`
   rather than the spec's `sqlc generate --check`.

## CI

`.github/workflows/native-backend.yml` runs on pushes/PRs touching native paths:
bootstrap pinned tools, `make gen-check`, `make lint`, `make build` on Ubuntu
with Go (from `go.mod`), Node 22, and stable Rust with rustfmt/clippy.
