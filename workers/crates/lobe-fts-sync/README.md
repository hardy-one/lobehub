# lobe-fts-sync

Native Rust worker crate for LobeHub full-text search synchronization. It consumes the
PostgreSQL `fts_search_sync_outbox` table with the baseline/Go claim, lease, fencing, backoff, and
dead-letter semantics, projects canonical PostgreSQL rows into every live Elasticsearch generation,
and provides a full-reindex CLI.

## Scope and `pg_search` boundary

The baseline `pg_search` provider is **not** an outbox projection sink:

- `packages/database/src/repositories/ftsSearch/pgSearch/dialect.ts:6-17` defines BM25 matching
  inline with `field @@@ query` and `paradedb.score(...)`.
- `packages/database/src/repositories/ftsSearch/pgSearch/index.ts:7-12` subclasses the shared
  PostgreSQL query backend (`postgres/backend.ts`) with that dialect.
- `packages/database/migrations/0093_add_bm25_indexes_with_icu.sql:13-300` creates BM25 indexes
  directly on the source tables (`agents`, `topics`, `files`, `messages`, ...).
- `apps/server/src/services/ftsSearch/index.ts:172-174` keeps pg_search candidate retrieval inline
  in the model queries; `apps/server/src/services/ftsSearchSync/runtime.ts:16-18` enables sync only
  when an Elasticsearch config exists, and the sync/reindex/document-projection pipeline contains
  no `pg_search` references.

This crate therefore implements only the Elasticsearch sink. It never creates or writes a
`pg_search` projection table or index, and it does not implement an FTS query API or gRPC/tonic
service (those belong to later Layer 2A/3 tasks).

## Modules

| Module | Responsibility |
| --- | --- |
| `config` | Baseline constants, `OutboxConfig`, `SyncConfig`, validation |
| `entity` | The 14 `FTS_SEARCH_DOCUMENT_ENTITIES`, aliases, physical generation names, source-table fencing |
| `mappings` | Declared ES mappings/analysis, schema fingerprints, projection compatibility, pruning |
| `outbox` | PostgreSQL claim/ack/fail/release, lease takeover, dead letters, stats, revision fences |
| `projection` | `ProjectionSource` + `PgProjectionSource` keyset/id projections for all 14 entities |
| `elasticsearch` | HTTP transport security, bulk, alias/generation resolution, field lookup, readiness, reindex operations |
| `sync` | `SyncService::drain_once` with bounded projection, byte-aware packing, ≤2 concurrent bulk requests, per-item settlement |
| `runner` | `AdaptiveBatch` + `SyncRunner` loop with backpressure, idle polling, and graceful shutdown |
| `reindex` | `ReindexService` apply/promote/retire/status |
| `bin/lobe-fts-sync` | `daemon`, `dead-letters`, and `reindex {apply,promote,retire,status}` CLI |

## Exported API

- `Outbox::{new, claim, acknowledge_many, fail_many, release_many, dead_letters,
  has_dead_letters, has_actionable_work, enqueue, stats, entity_stats, read_high_water_revision,
  read_committed_revision_boundary, reserve_revision_with_write_fence,
  assert_capture_infrastructure}`
- `SyncService::{new, drain_once, verify_readiness, has_dead_letters}` and `DrainResult`,
  `BulkRequestSample`
- `SyncRunner::{new, run, run_with_observer}`, `AdaptiveBatch`, `RunSummary`, `shutdown_channel`
- `ElasticsearchClient::{new, bulk, get_generation_targets, get_index_fields,
  assert_sync_aliases, ensure_index, ensure_alias, describe_generations, promote_alias,
  mark_generation_superseded, close_index, refresh, count}`
- `PgProjectionSource` implementing `ProjectionSource::{build_by_ids, build_batch}`
- `ReindexService::{apply, promote, retire, status}`

## CLI

Run from the `workers` workspace:

```bash
cargo run -p lobe-fts-sync -- reindex --help
cargo run -p lobe-fts-sync -- reindex apply --entity agents --yes \
  --database-url "$DATABASE_URL" --elasticsearch-url "$ES_URL" \
  --index-namespace "$ES_INDEX_NAMESPACE" --allow-insecure-http

cargo run -p lobe-fts-sync -- reindex promote --entity agents --generation test-agents-v1 --yes
cargo run -p lobe-fts-sync -- reindex retire --entity agents --yes
cargo run -p lobe-fts-sync -- reindex status

cargo run -p lobe-fts-sync -- daemon --once --yes
cargo run -p lobe-fts-sync -- daemon --yes --interval-seconds 1

cargo run -p lobe-fts-sync -- dead-letters --limit 100
```

Connection settings fall back to `DATABASE_URL`, `ES_URL`, `ES_API_KEY`,
`ES_INDEX_NAMESPACE`, and `ES_ALLOW_INSECURE_HTTP`. `daemon` and mutating reindex commands
require `--yes`; parse/validation errors exit `2` with usage, runtime errors exit `1`, and
successful runs exit `0`. `daemon` exits non-zero for a bounded run that leaves failed or
dead-letter work, and exits `0` after a graceful `SIGINT`/`SIGTERM` shutdown of continuous mode.

## Baseline parity constants

| Constant | Value | Baseline |
| --- | --- | --- |
| `FTS_SEARCH_SYNC_BULK_MAX_BYTES` | `50 * 1024 * 1024` | `apps/server/src/services/ftsSearchSync/service.ts:20` |
| `FTS_SEARCH_SYNC_CLAIM_LIMIT` | `100` | `service.ts:21` |
| `FTS_SEARCH_SYNC_MAX_BULK_REQUESTS` | `2` | `service.ts:22` |
| `FTS_SEARCH_SYNC_PROJECTION_BATCH_SIZE` | `100` | `service.ts:23` |
| `FTS_SEARCH_SYNC_MAX_CONCURRENT_BULK_REQUESTS` | `2` | task specification (hard concurrency cap) |
| lease duration | `300s` | `packages/database/src/repositories/ftsSearchSyncOutbox/index.ts:556` |
| max attempts | `36` | `ftsSearchSyncOutbox/index.ts:48` |
| backoff base / cap | `30s` / `3600s` | `ftsSearchSyncOutbox/index.ts:560-564, 662-666` |
| max error chars | `2000` | `ftsSearchSyncOutbox/index.ts:278-279` |
| document content prefix | `1_000_000` chars | `packages/database/src/repositories/ftsSearchDocument/builder.ts:69, 936` |

## Adaptive batching, backpressure, and bounds

- Claim size is capped at 100; projection queries request at most 100 ids.
- `AdaptiveBatch` doubles the claim limit on full healthy drains (up to `claim_limit`) and halves
  it on partial drains or any failure/dead-letter event (floor 1). The runner sleeps
  `idle_poll_interval` when no actionable work remains and exponential retry backoff
  (`retry_backoff_base` … `retry_backoff_cap`) after failed drains.
- Operations are packed greedily into requests whose encoded NDJSON bytes never exceed
  `bulk_max_bytes` (default 50 MiB); a single oversized generation dead-letters permanently
  without issuing a bulk request.
- At most two bulk HTTP requests are in flight (`JoinSet::len() < max_concurrent_bulk_requests`),
  bounding in-flight payload memory to two bulk budgets; request tails are only flushed where the
  soft `max_bulk_requests_per_drain` budget (default 2) allows so a started multi-generation work
  always finishes.
- Shutdown is checked only between drains: claimed rows in the active drain are acknowledged,
  failed, or released before exiting.

## Full reindex data source and boundary

`reindex apply` reserves a revision with `reserve_revision_with_write_fence`, creates/validates
each physical generation via `PUT /<alias>-v<n>[-r<run_id>]`, and keyset-scans the canonical
PostgreSQL source tables through `PgProjectionSource::build_batch` (`ORDER BY id`, `LIMIT
--batch-size`). It writes `external_gte` documents at the reserved revision, then ensures aliases
(creating a missing alias or leaving an alias serving another generation for explicit `promote`).

Not covered by this implementation (documented gaps):

- No durable reindex checkpoint/run file. Re-running `apply` with the same `--run-id` re-scans from
  the start; the reserved revision plus `external_gte` makes the replay idempotent.
- No `--in-place`, `--rebuild-current`, `--purge`, or checkpoint resume modes; `retire` closes
  detached generations and never deletes them.
- No parallel entity/range backfill workers, migration lock protocol, or capture-infrastructure
  installer/definition-hash verification (`assert_capture_infrastructure` checks the version marker
  `capture = 2` plus the required GIN index).
- `ensure_index` verifies `dynamic`, `_meta` identity/fingerprint, and analysis settings, but does
  not recursively diff every mapping property against the declared mapping.
- `promote` does not verify checkpoint-backed backfill completeness; it trusts `_meta.reindex_run_id`
  plus the operator's explicit `--generation`/`--version` selection and the idle-outbox gate.

## Tests

```bash
cd workers
cargo test -p lobe-fts-sync
cargo fmt -p lobe-fts-sync -- --check
cargo clippy -p lobe-fts-sync --all-targets -- -D warnings
```

Integration tests create temporary PostgreSQL 17 databases (through `lobe-postgres`) and drop
them after each test (with a drop-guard fallback), and use a loopback mock Elasticsearch HTTP
server that records every request; no real Elasticsearch or public network is used.
