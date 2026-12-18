# lobe-worker

Native `lobe-worker` Tonic gRPC service implementing
`lobehub.internal.v1.WorkerService`
(`proto/lobehub/internal/v1/worker.proto`). The worker runs as a standalone
process and exposes document parsing/chunking, token counting, media
processing, and `lobe-collab` CRDT computation.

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

No test is skipped and no test accesses the network beyond loopback Tonic.

## Known gaps / not in this task

- `lobe-fts-sync` RPCs are not exposed yet; they remain a follow-up.
- No persistent room/document state, snapshot storage, or disk/database
  orchestration: the collab RPCs are stateless pure computation. Room lifecycle
  and update persistence belong to the gateway/storage layers.
- Awareness/presence, undo/redo, subdocuments, v2 updates, and Lexical/LiteXML
  compatibility are not provided by `lobe-collab` (see its README).
- `EditCollabDocument` is a convenience for server-side edits and deterministic
  tests; normal collaborative clients exchange Yjs updates. An edit that makes
  the raw Markdown unprojectable (for example raw HTML) fails with
  `INVALID_ARGUMENT`.
