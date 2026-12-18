# lobe-worker

Native `lobe-worker` Tonic gRPC service implementing
`lobehub.internal.v1.WorkerService`
(`proto/lobehub/internal/v1/worker.proto`). The worker runs as a standalone
process and exposes document parsing/chunking, token counting, media
processing, `lobe-collab` CRDT computation, and bounded `lobe-fts-sync`
outbox/status operations.

All RPCs share one guardrail pipeline (LOBE-626):

- a process-wide concurrency semaphore (`max_concurrency`, `overload_policy`);
- a per-RPC deadline from `RequestOptions.timeout_ms` or the `grpc-timeout`
  metadata header, clamped to `max_timeout`;
- input admission checks before work is handed to `spawn_blocking` or FFmpeg;
- a gRPC message size cap (`max_message_size`) applied to every request and
  response.

## WorkerService RPCs

Existing 11 RPCs are unchanged: `ParseDocument`, `ChunkDocument`,
`CountTokens`, `ProbeImage`, `ResizeImage`, `ThumbnailImage`,
`ConvertImage`, `BlurHashImage`, `ProbeMedia`, `ExtractFrames`,
`TranscodeMedia`.

LOBE-638 appends six pure-compute `lobe-collab` RPCs. They never access a
database, network, or filesystem, and all heavy work runs in
`spawn_blocking` under the shared semaphore/deadline guardrails.

| RPC | Request | Response | Semantics |
| --- | --- | --- | --- |
| `CreateCollabDocument` | one of `markdown`/`block_json`; optional `client_id` | `snapshot`, `state_update`, `state_vector`, `client_id` | Materializes canonical Markdown or Block JSON into a fresh Y.Doc and returns an LCS1 snapshot, full-state v1 update, and canonical v1 state vector. An explicitly empty `markdown` creates an empty document. |
| `ApplyCollabUpdates` | base `snapshot` or `state_update`; repeated `updates` | `snapshot`, `state_update`, `state_vector`, `changed` | Applies Yjs v1 updates in the supplied order. Out-of-order updates may buffer until dependencies arrive; duplicate updates are idempotent. `changed` is true when at least one update introduced changes during this request; an empty `updates` list is a no-op returning the base unchanged. |
| `SyncCollabDocument` | base `snapshot` or `state_update`; `remote_state_vector` | `diff_update`, `state_vector` | Two-step sync: returns the v1 diff update containing operations the peer at `remote_state_vector` has not seen, plus the local state vector. The peer applies `diff_update` via `ApplyCollabUpdates`. |
| `CompressCollabUpdates` | repeated `updates` | `snapshot`, `state_vector` | Calls `lobe_collab::compress_updates`; equivalent to applying the updates sequentially, deterministic for the same history, and independent of delivery order. An empty `updates` list yields the empty document snapshot. |
| `ProjectCollabDocument` | base `snapshot` or `state_update` | `block_json`, `markdown`, `state_vector` | Projects to canonical compact Block JSON and canonical Markdown (non-empty Markdown ends with a single `\n`; empty document is zero bytes). |
| `EditCollabDocument` | base `snapshot` or `state_update`; one `insert` or `delete` | `snapshot`, `state_update`, `state_vector`, `changed` | Applies one local text edit. Offsets and lengths are UTF-16 code units, matching Yjs/lobe-collab. `changed` compares raw content before/after, so delete-only edits are reported correctly. The resulting raw Markdown must remain projectable; unsupported constructs return `INVALID_ARGUMENT`. |

### Base field rules

- `ApplyCollabUpdates`, `SyncCollabDocument`, `ProjectCollabDocument`, and
  `EditCollabDocument` accept exactly one non-empty base field: `snapshot` or
  `state_update`.
- Providing both, or neither, returns `INVALID_ARGUMENT`. An empty `snapshot`
  is treated as absent (a valid LCS1 snapshot is never empty).
- `state_update` is a full-state lib0 v1 update; `snapshot` is an LCS1
  compressed snapshot produced by `CreateCollabDocument`,
  `ApplyCollabUpdates`, `CompressCollabUpdates`, or `EditCollabDocument`.

### Client ID semantics and non-determinism

`CreateCollabDocument.client_id` is optional and must be in
`0..=2^53-1`; larger values return `INVALID_ARGUMENT`. When omitted, `yrs`
generates a random 53-bit client id and the response reports it.

`yrs` inserts materialized content under the document's client id, so two
replicas that independently materialize the same Markdown/Block JSON without a
shared client id get different CRDT history, snapshots, and full-state updates.
Supplying the same fixed `client_id` plus the same normalized content yields
byte-identical snapshots/updates. Do not merge two independently materialized
documents with different client ids as independent creations — that duplicates
content; either agree on a fixed `client_id` or materialize once and distribute
the snapshot/update. See `../lobe-collab/README.md` ("CRDT and sync behaviour",
"Snapshot compression", and "Known gaps").

### Payload formats

- `markdown` and `block_json` are UTF-8 bytes. Invalid UTF-8 returns
  `INVALID_ARGUMENT`.
- `snapshot` uses the `LCS1` container from `lobe-collab` (magic `LCS1`,
  version 1, normalized Block JSON, sorted state vector, full-state v1 update).
- `state_update`, `update`, `diff_update`, and every element of `updates` are
  lib0/yrs v1 updates. `state_vector` is the canonical v1 encoding (entries
  sorted by client).
- `block_json` uses canonical Block JSON version 1; unknown fields, unknown node
  types, and unsupported versions are rejected.

## Collab limits and configuration

Input/output admission limits are enforced per RPC and configurable through
environment variables and CLI flags. All values must be greater than zero;
over-limit requests return `RESOURCE_EXHAUSTED`.

| Field | Default | Env | CLI | Applies to |
| --- | --- | --- | --- | --- |
| `max_collab_markdown_bytes` | 8 MiB | `LOBE_WORKER_MAX_COLLAB_MARKDOWN_BYTES` | `--max-collab-markdown-bytes` | `markdown` input, `insert.text`, projected `markdown` output |
| `max_collab_block_json_bytes` | 16 MiB | `LOBE_WORKER_MAX_COLLAB_BLOCK_JSON_BYTES` | `--max-collab-block-json-bytes` | `block_json` input, projected `block_json` output |
| `max_collab_update_bytes` | 16 MiB | `LOBE_WORKER_MAX_COLLAB_UPDATE_BYTES` | `--max-collab-update-bytes` | aggregate `updates` bytes, `state_update` input, `state_update`/`diff_update` output |
| `max_collab_snapshot_bytes` | 32 MiB | `LOBE_WORKER_MAX_COLLAB_SNAPSHOT_BYTES` | `--max-collab-snapshot-bytes` | `snapshot` input and output |
| `max_collab_updates` | 1024 | `LOBE_WORKER_MAX_COLLAB_UPDATES` | `--max-collab-updates` | number of updates in `ApplyCollabUpdates` and `CompressCollabUpdates` |
| `max_collab_state_vector_bytes` | 1 MiB | `LOBE_WORKER_MAX_COLLAB_STATE_VECTOR_BYTES` | `--max-collab-state-vector-bytes` | `remote_state_vector` input and `state_vector` output |

`max_message_size` (default 80 MiB) remains the outer gRPC request/response cap.
Default timeouts remain `LOBE_WORKER_DEFAULT_TIMEOUT_MS` /
`LOBE_WORKER_MAX_TIMEOUT_MS` (30 s / 300 s). Input limits are checked before
spawning blocking work; output limits are checked before returning a response.
The limits are admission-level memory controls, not an OS-level RSS cgroup.

## Error mapping

`lobe-collab` typed errors map to gRPC statuses with generic messages; raw
decoder/yrs error strings and internal paths are never returned.

| `CollabError` / condition | gRPC code | Message |
| --- | --- | --- |
| `EmptyUpdate` | `INVALID_ARGUMENT` | `collab update payload is empty` |
| `DecodeUpdate` | `INVALID_ARGUMENT` | `collab update payload could not be decoded` |
| `ApplyUpdate` | `INVALID_ARGUMENT` | `collab update could not be applied` |
| `DecodeStateVector` | `INVALID_ARGUMENT` | `collab state vector could not be decoded` |
| `InvalidSnapshot` (truncated, bad magic/version, inconsistent payload) | `DATA_LOSS` | `collab snapshot is corrupt or unsupported` |
| `InvalidBlockJson` | `INVALID_ARGUMENT` | `collab block JSON is invalid` |
| `InvalidDocument` | `INVALID_ARGUMENT` | `collab document model is invalid` |
| `UnsupportedMarkdown` | `INVALID_ARGUMENT` | `collab markdown uses an unsupported construct` |
| `InvalidMarkdown` | `INVALID_ARGUMENT` | `collab markdown is invalid` |
| `Transaction` | `INTERNAL` | `collab document transaction unavailable` |
| `OutOfBounds` / surrogate split | `INVALID_ARGUMENT` | `collab text edit is out of bounds or splits a UTF-16 code point` |
| Missing/conflicting base or create source, invalid UTF-8, missing edit, `client_id >= 2^53` | `INVALID_ARGUMENT` | request-specific validation message |
| Any `max_collab_*` limit exceeded | `RESOURCE_EXHAUSTED` | message names the exceeded limit |

Timeout and concurrency semantics are inherited from LOBE-626:

- an expired per-RPC deadline returns `DEADLINE_EXCEEDED` and increments
  `timed_out`; the current release does not preempt Rust blocking work, so a
  timed-out blocking task keeps its concurrency permit until the thread exits;
- overload policy `reject` and a `queue` wait that exceeds the deadline return
  `RESOURCE_EXHAUSTED` (the queue path increments `rejected_overload`);
- client cancellation drops the request future; the service remains healthy
  and permits are released when in-flight work finishes.

## FTS sync RPCs (LOBE-645)

LOBE-645 appends three `lobe-fts-sync` RPCs backed by `SyncService`,
`ReindexService`, `Outbox`, and `PgProjectionSource`:

| RPC | Request | Response | Semantics |
| --- | --- | --- | --- |
| `FtsSyncDrain` | optional `claim_limit` (1..=100; default 100) | `claimed`, `acknowledged`, `released`, `failed`, `dead`, `bulk_bytes`, `bulk_items`, `bulk_requests`, `has_more` | Runs one bounded `SyncService::drain_once(limit)`: claims ready outbox rows, projects them, writes/reconciles them against every live Elasticsearch generation, then acknowledges, fails/dead-letters, or releases each row. `bulk_request_samples` telemetry is intentionally omitted from the gRPC response (available in the `lobe-fts-sync` runner/CLI). |
| `FtsSyncStatus` | — | `ready`, `readiness_error`, `has_dead_letters`, `outbox` | Calls `SyncService::verify_readiness()`, `has_dead_letters()`, and `Outbox::stats()`. Readiness failures (capture marker missing, missing/non-writable aliases, tombstone/schema mismatches, unreachable Elasticsearch) are returned in-band as `ready=false` plus a sanitized `readiness_error`; outbox query failures still return a gRPC error. |
| `FtsReindexStatus` | — | `namespace`, `entities[]`, `outbox` | Read-only `ReindexService::status()` mapping: namespace, every entity's `alias`/`declared_index`/`declared_version`/`declared_fingerprint`/`classification`/`action`, each generation's `index`/`state`/`aliased`/`is_write_index`/`matches_declared`/`version`/`reindex_run_id`/`schema_fingerprint`/`superseded_by_reindex_run_id`, and the live generation (`None` when missing). |

`FtsOutboxStats` maps every `OutboxStats` field (`dead`, `pending`, `ready`,
`retrying`, `in_flight`, `expired_leases`, `high_water_revision`,
`oldest_active_revision` optional, `oldest_ready_age_seconds`, `revision_lag`)
and the per-entity `FtsOutboxEntityStats` map. As in `lobe-fts-sync`, only the
aggregate `oldest_ready_age_seconds` is computed; per-entity values are `0.0`.

### Destructive reindex boundary and `pg_search`

Destructive full-reindex mutations (`apply`, `promote`, `retire`) are
intentionally **not** exposed over gRPC. They remain operator-only
`lobe-fts-sync` CLI commands (`reindex apply|promote|retire`) with explicit
`--yes` confirmation, so a worker RPC cannot create, promote, or close search
generations without an operator approval flow. A future extension point is
audited mutation RPCs gated by an operator role and approval token, or an
asynchronous job handle that reports progress rather than holding a request
open; neither exists in this task.

`pg_search` is not an outbox projection sink: in LobeHub it is an inline
PostgreSQL BM25 index (`@@@` / `paradedb.score` on source tables), not an
outbox-driven Elasticsearch-style sink. These RPCs therefore only project into
Elasticsearch; see `../lobe-fts-sync/README.md` ("Scope and `pg_search`
boundary").

### Configuration and lazy initialization

FTS connection settings reuse the existing `lobe-fts-sync` environment variable
names; no worker-prefixed copies are introduced:

| Variable | Required | Meaning |
| --- | --- | --- |
| `DATABASE_URL` | yes when any FTS setting is present | PostgreSQL DSN whose `fts_search_sync_outbox` and source tables are synchronized |
| `ES_URL` | yes | Elasticsearch base URL (HTTPS unless loopback or `ES_ALLOW_INSECURE_HTTP=true`) |
| `ES_INDEX_NAMESPACE` | yes | Search index namespace (aliases become `<namespace>-<entity>`) |
| `ES_API_KEY` | required unless `ES_ALLOW_INSECURE_HTTP=true` | Elasticsearch API key; never sent over plaintext HTTP to a non-loopback host |
| `ES_ALLOW_INSECURE_HTTP` | no (default `false`) | Set to `true` to allow plaintext Elasticsearch/omitting the API key |

The runtime is optional and lazily initialized on the first FTS RPC. A worker
without any of those settings starts normally and keeps serving
parse/token/media/collab RPCs; FTS calls then return `FAILED_PRECONDITION`
(`FTS sync is not configured`). If only some settings are present, the call
returns `FAILED_PRECONDITION` naming the missing environment variables. This
trade-off avoids failing non-FTS deployments at startup when FTS is not
deployed, while still surfacing configuration errors on the first FTS call.

Initialization builds a PostgreSQL pool (8 connections max, 10 s acquire
timeout), a validated `ElasticsearchClient`, `SyncService`/`ReindexService`, and
`Outbox` with the baseline `SyncConfig::default()` / `OutboxConfig::default()`
values (claim 100, projection batch 100, 50 MiB bulk budget, at most 2
concurrent bulk requests, 300 s lease, 36 attempts, 30 s..3600 s backoff).
Successful initialization is cached for the worker's lifetime; a failed
initialization is not cached, so a later request retries after a transient
outage. On graceful shutdown (`RunningServer::shutdown`) the cached pool is
closed explicitly, and dropping the service releases any remaining resources.

The Elasticsearch HTTP client uses the worker's `max_timeout` as its
per-request timeout; the per-RPC deadline still bounds and cancels the whole
call. No DSN, API key, SQL text, URL, or internal path is included in gRPC
statuses or `readiness_error`.

### FTS concurrency, timeouts, and limits

FTS RPCs use an **independent** concurrency semaphore so long database or
Elasticsearch work cannot exhaust the parse/media/collab pool:

| Setting | Default | Env | CLI |
| --- | --- | --- | --- |
| `fts_max_concurrency` | 2 | `LOBE_WORKER_FTS_MAX_CONCURRENCY` | `--fts-max-concurrency` |

`max_concurrency` continues to bound parse/token/media/collab RPCs; total
in-flight work can therefore reach at most `max_concurrency +
fts_max_concurrency`. The same `overload_policy` (`queue` or `reject`) applies
to the FTS semaphore. `WorkerStats.in_flight` and `max_in_flight_observed`
count both pools.

- Per-RPC deadline: `RequestOptions.timeout_ms` or `grpc-timeout`, clamped to
  `max_timeout` (default 30 s, max 300 s), applies to initialization and to
  every FTS operation. Expiry returns `DEADLINE_EXCEEDED` and increments
  `timed_out`.
- Cancellation: a client cancellation drops the request future, which cancels
  in-flight `sqlx`/`reqwest` operations and releases the FTS permit; the worker
  stays healthy.
- Claim limit: `FtsSyncDrain.claim_limit` is optional; omitted uses 100 and
  explicit values must be in `1..=100`. `0` or values above 100 return
  `INVALID_ARGUMENT` before any outbox claim.
- `FtsSyncStatus` and `FtsReindexStatus` run with the same deadline and
  concurrency guardrails; `FtsReindexStatus` fans out over all 14 entity
  aliases sequentially and is bounded by its deadline.

### FTS error mapping

`lobe-fts-sync` errors map to fixed, sanitized gRPC statuses:

| Condition | gRPC code | Message shape |
| --- | --- | --- |
| `claim_limit` outside 1..=100 | `INVALID_ARGUMENT` | `claim_limit must be between 1 and 100` |
| `FtsSyncError::InvalidArgument` | `INVALID_ARGUMENT` | `FTS sync request is invalid` |
| FTS not configured, incomplete, or invalid `ES_URL`/API-key transport config | `FAILED_PRECONDITION` | missing-variable or generic configuration message |
| `FtsSyncError::Config` during an operation | `FAILED_PRECONDITION` | `FTS sync configuration is invalid` |
| Database pool closed/timed out, I/O, TLS, protocol errors | `UNAVAILABLE` | `FTS sync database is unavailable` |
| `FtsSyncError::Http` (Elasticsearch request failure/non-2xx) | `UNAVAILABLE` | `FTS sync search backend is unavailable` |
| Other `sqlx::Error`, invalid response shape, projection, reindex, fs errors | `INTERNAL` | class-specific generic message |
| Deadline expired / timed out | `DEADLINE_EXCEEDED` | `request timed out` |
| FTS concurrency limit reached (`reject` or queue timeout) | `RESOURCE_EXHAUSTED` | `worker FTS concurrency limit reached` |

`FtsSyncStatus` converts readiness-check failures into `ready=false` with a
class-specific `readiness_error` (for example capture infrastructure not
ready, search aliases/mappings not ready, or search backend unavailable)
instead of failing the RPC; the outbox summary is then still returned.

## Tests

```bash
cd workers
cargo test -p lobe-worker
cargo fmt --all -- --check
cargo clippy -p lobe-worker --all-targets -- -D warnings

cd .. && make gen-check   # buf generation + Go/Rust/TS + sqlc drift check
cd proto && buf lint && buf breaking --against buf.baseline.bin
go build ./...
```

Collab coverage lives in:

- `tests/collab_e2e.rs` — real Tonic server on an ephemeral port: Markdown/Block
  JSON creation, fixed vs random client ids, multi-client out-of-order
  convergence, idempotency, two-step sync, deterministic compression,
  projection, UTF-16 edits, delete-only `changed`, and empty documents;
- `tests/collab_guardrails.rs` — every malformed/corrupt/invalid input error
  code, over-limit payloads for all caps, shared concurrency semaphore, queue
  timeout, actual per-RPC timeout, client cancellation, and no-internal-leak
  assertions;
- `tests/collab_config.rs` — env and CLI configuration of the new limits,
  defaults, and zero-limit rejection.

FTS coverage lives in:

- `tests/fts_e2e.rs` — real Tonic server against a real PostgreSQL 17 temporary
  database (the `lobe-fts-sync` fixture schema) and a loopback mock
  Elasticsearch: unconfigured worker still serves parse/token/collab while all
  three FTS RPCs return `FAILED_PRECONDITION`; successful drain with external
  versioned bulk, ack counters, outbox deletion and mock bulk verification;
  `claim_limit` bounds; permanent bulk failure dead-letters a row; readiness
  true/mismatch/missing/non-writable alias and dead-letter visibility; reindex
  status mapping over all 14 entities plus Elasticsearch 500/invalid-shape
  error codes.
- `tests/fts_guardrails.rs` — independent FTS semaphore (parse/token RPCs keep
  working while an FTS request is in flight and a second FTS request is
  rejected), `FtsSyncStatus`/`FtsReindexStatus` deadlines, and client
  cancellation without waiting for the mock Elasticsearch delay.
- `tests/fts_config.rs` — existing env-name parsing (`DATABASE_URL`, `ES_URL`,
  `ES_API_KEY`, `ES_INDEX_NAMESPACE`, `ES_ALLOW_INSECURE_HTTP`), redacted
  `Debug`, CLI override/zero rejection, lazy-init `FAILED_PRECONDITION`/
  `UNAVAILABLE` mapping without secret leakage, retry after failed init,
  graceful shutdown closing the cached PG pool, and temporary database/mock
  listener cleanup.

No test is skipped and no test accesses the network beyond loopback Tonic,
PostgreSQL 17 (`lobe-postgres`), and the loopback mock Elasticsearch. Each
PostgreSQL test creates a uniquely named temporary database and drops it with
an assertion (and a drop-guard fallback); no external Elasticsearch is used.

## Known gaps / not in this task

- Destructive reindex mutations (`apply`/`promote`/`retire`) are CLI-only by
  design (see "Destructive reindex boundary").
- `FtsSyncDrain` does not stream progress or return `bulk_request_samples`;
  callers needing per-request telemetry use the `lobe-fts-sync` runner/CLI.
- `FtsSyncStatus` recomputes readiness on every call (no caching) and maps the
  aggregate/per-entity outbox counters; there are no FTS-specific Prometheus
  metrics or tracing spans beyond the shared worker counters.
- `pg_search` is not an outbox sink and is not projected by these RPCs.
- No multi-request/continuous drain RPC, entity filter for reindex status, or
  background drain job API is provided; each RPC is one bounded operation.
- No persistent room/document state, snapshot storage, or disk/database
  orchestration: the collab RPCs are stateless pure computation. Room lifecycle
  and update persistence belong to the gateway/storage layers.
- Awareness/presence, undo/redo, subdocuments, v2 updates, and Lexical/LiteXML
  compatibility are not provided by `lobe-collab` (see its README).
- `EditCollabDocument` is a convenience for server-side edits and deterministic
  tests; normal collaborative clients exchange Yjs updates. An edit that makes
  the raw Markdown unprojectable (for example raw HTML) fails with
  `INVALID_ARGUMENT`.
