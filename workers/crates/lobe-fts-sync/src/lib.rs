//! Native full-text search sync worker.
//!
//! Consumes the PostgreSQL `fts_search_sync_outbox` table using the same claim, lease, fencing,
//! backoff, and dead-letter semantics as the baseline `FtsSearchSyncOutboxRepository`, projects
//! projected documents into every live Elasticsearch generation, and provides a reindex CLI.
//!
//! `pg_search` is intentionally not a sink: in the baseline it is an inline PostgreSQL BM25 index
//! queried through `PgSearchFtsSearchBackend`, not an outbox-driven projection. This crate never
//! creates or writes a `pg_search` projection table or index.

pub mod config;
pub mod elasticsearch;
pub mod entity;
pub mod error;
pub mod mappings;
pub mod outbox;
pub mod projection;
pub mod reindex;
pub mod runner;
pub mod sync;

pub use config::{
    OutboxConfig, SyncConfig, FTS_SEARCH_DOCUMENT_CONTENT_MAX_CHARS,
    FTS_SEARCH_SYNC_BULK_MAX_BYTES, FTS_SEARCH_SYNC_CLAIM_LIMIT,
    FTS_SEARCH_SYNC_DEFAULT_BACKOFF_BASE_SECONDS, FTS_SEARCH_SYNC_DEFAULT_BACKOFF_CAP_SECONDS,
    FTS_SEARCH_SYNC_DEFAULT_LEASE_SECONDS, FTS_SEARCH_SYNC_MAX_ATTEMPTS,
    FTS_SEARCH_SYNC_MAX_BULK_REQUESTS, FTS_SEARCH_SYNC_MAX_CONCURRENT_BULK_REQUESTS,
    FTS_SEARCH_SYNC_MAX_ERROR_CHARS, FTS_SEARCH_SYNC_PROJECTION_BATCH_SIZE,
};
pub use elasticsearch::{
    AliasOutcome, BulkItemError, BulkItemOutcome, BulkResponse, BulkResponseItem,
    ElasticsearchClient, ElasticsearchConfig, GenerationDescription, GenerationState,
    IndexFieldsResult, SyncIndexIdentity,
};
pub use entity::{
    capture_source_tables, parse_physical_index_name, Entity, PhysicalIndexIdentity,
    FTS_SEARCH_DOCUMENT_ENTITIES,
};
pub use error::{FtsSyncError, Result};
pub use mappings::{
    analysis_settings, build_index_meta, find_schema_mismatch, index_create_body, index_definition,
    mapping_properties, projection_compatibility, prune_document, schema_fingerprint,
    stable_stringify, ProjectionCompatibility, SchemaMismatch,
};
pub use outbox::{
    DeadLetter, FailResult, Failure, NewItem, Outbox, OutboxEntityStats, OutboxStats, Work,
};
pub use projection::{PgProjectionSource, ProjectedDocument, ProjectionSource};
pub use reindex::{
    EntityGenerationStatus, EntityReindexResult, PromoteEntityResult, PromoteOptions,
    ReindexApplyOptions, ReindexApplyResult, ReindexService, ReindexStatusResult,
    RetireEntityResult,
};
pub use runner::{AdaptiveBatch, RunSummary, SyncRunner};
pub use sync::{BulkEntitySample, BulkRequestResult, BulkRequestSample, DrainResult, SyncService};
