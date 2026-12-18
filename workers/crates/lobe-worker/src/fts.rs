//! Lazy `lobe-fts-sync` runtime wiring, proto conversion, and error mapping.
//!
//! The PostgreSQL pool, Elasticsearch client, `SyncService`, and
//! `ReindexService` are only built when an FTS RPC is first invoked. A worker
//! without FTS configuration therefore keeps serving parse/token/media/collab
//! RPCs, while FTS calls return `FAILED_PRECONDITION`.

use std::sync::Arc;
use std::time::Duration;

use lobe_fts_sync::reindex::GenerationSummary;
use lobe_fts_sync::{
    DrainResult, ElasticsearchClient, ElasticsearchConfig, EntityGenerationStatus, FtsSyncError,
    Outbox, OutboxConfig, OutboxStats, PgProjectionSource, ProjectionSource, ReindexService,
    ReindexStatusResult, SyncConfig, SyncService, FTS_SEARCH_SYNC_CLAIM_LIMIT,
};
use lobe_proto::internal::v1 as pb;
use sqlx::postgres::PgPoolOptions;
use sqlx::PgPool;
use tokio::sync::OnceCell;
use tonic::Status;

use crate::config::FtsConfig;

const FTS_POOL_MAX_CONNECTIONS: u32 = 8;
const FTS_POOL_ACQUIRE_TIMEOUT: Duration = Duration::from_secs(10);

/// Cached FTS runtime components, created on the first FTS RPC.
pub(crate) struct FtsServices {
    pool: PgPool,
    sync: Arc<SyncService>,
    reindex: ReindexService,
}

/// Lazily initialized FTS dependency graph shared by every worker clone.
#[derive(Clone)]
pub(crate) struct FtsRuntime {
    config: FtsConfig,
    es_request_timeout: Duration,
    services: Arc<OnceCell<Arc<FtsServices>>>,
}

impl FtsRuntime {
    pub(crate) fn new(config: FtsConfig, es_request_timeout: Duration) -> Self {
        Self {
            config,
            es_request_timeout,
            services: Arc::new(OnceCell::new()),
        }
    }

    /// Returns the cached FTS services, initializing them on first use.
    ///
    /// Failed initialization is not cached, so a later request can recover
    /// after a transient database outage.
    pub(crate) async fn services(&self) -> Result<Arc<FtsServices>, Status> {
        self.services
            .get_or_try_init(|| self.initialize())
            .await
            .cloned()
    }

    async fn initialize(&self) -> Result<Arc<FtsServices>, Status> {
        if !self.config.is_configured() {
            return Err(Status::failed_precondition(
                "FTS sync is not configured (set DATABASE_URL, ES_URL, ES_INDEX_NAMESPACE)",
            ));
        }
        let missing = self.config.missing_required();
        if !missing.is_empty() {
            return Err(Status::failed_precondition(format!(
                "FTS sync configuration is incomplete: missing {}",
                missing.join(", ")
            )));
        }

        let es_config = ElasticsearchConfig {
            base_url: trimmed_value(self.config.elasticsearch_url.as_deref()),
            api_key: {
                let value = trimmed_value(self.config.elasticsearch_api_key.as_deref());
                (!value.is_empty()).then_some(value)
            },
            index_namespace: trimmed_value(self.config.index_namespace.as_deref()),
            request_timeout: self.es_request_timeout,
            allow_insecure_http: self.config.allow_insecure_http,
        };
        let client = ElasticsearchClient::new(es_config).map_err(|_| {
            Status::failed_precondition("FTS sync Elasticsearch configuration is invalid")
        })?;

        let database_url = trimmed_value(self.config.database_url.as_deref());
        let pool = PgPoolOptions::new()
            .max_connections(FTS_POOL_MAX_CONNECTIONS)
            .acquire_timeout(FTS_POOL_ACQUIRE_TIMEOUT)
            .connect(&database_url)
            .await
            .map_err(|error| match error {
                sqlx::Error::Configuration(_) => {
                    Status::failed_precondition("FTS sync database configuration is invalid")
                }
                _ => Status::unavailable("FTS sync database is unavailable"),
            })?;

        let outbox = Outbox::new(pool.clone(), OutboxConfig::default())
            .map_err(|_| Status::failed_precondition("FTS sync configuration is invalid"))?;
        let projection = Arc::new(PgProjectionSource::new(pool.clone()));
        let sync_projection: Arc<dyn ProjectionSource> = projection.clone();
        let reindex_projection: Arc<dyn ProjectionSource> = projection;
        let client = Arc::new(client);
        let sync = SyncService::new(
            SyncConfig::default(),
            outbox.clone(),
            sync_projection,
            Arc::clone(&client),
        )
        .map_err(|_| Status::failed_precondition("FTS sync configuration is invalid"))?;
        let reindex = ReindexService::new(outbox, reindex_projection, client);
        Ok(Arc::new(FtsServices {
            pool,
            sync: Arc::new(sync),
            reindex,
        }))
    }

    /// Closes the cached PostgreSQL pool if FTS was initialized.
    pub(crate) async fn close(&self) {
        if let Some(services) = self.services.get() {
            services.pool.close().await;
        }
    }
}

fn trimmed_value(value: Option<&str>) -> String {
    value.map(str::trim).unwrap_or_default().to_string()
}

/// Validates the optional claim limit against the lobe-fts-sync baseline.
pub(crate) fn validate_claim_limit(claim_limit: Option<u32>) -> Result<usize, Status> {
    match claim_limit {
        None => Ok(FTS_SEARCH_SYNC_CLAIM_LIMIT),
        Some(limit) => {
            let limit = usize::try_from(limit).map_err(|_| invalid_claim_limit())?;
            if limit == 0 || limit > FTS_SEARCH_SYNC_CLAIM_LIMIT {
                return Err(invalid_claim_limit());
            }
            Ok(limit)
        }
    }
}

fn invalid_claim_limit() -> Status {
    Status::invalid_argument(format!(
        "claim_limit must be between 1 and {FTS_SEARCH_SYNC_CLAIM_LIMIT}"
    ))
}

/// Runs one bounded outbox drain through the cached `SyncService`.
pub(crate) async fn drain(
    services: &FtsServices,
    claim_limit: usize,
) -> Result<pb::FtsSyncDrainResponse, FtsSyncError> {
    let result = services.sync.drain_once(claim_limit).await?;
    Ok(drain_result_to_proto(result))
}

/// Collects readiness, dead-letter status, and outbox counters.
///
/// Readiness failures are reported in-band (`ready=false` plus a sanitized
/// `readiness_error`) instead of failing the RPC; outbox query failures still
/// surface as gRPC errors through [`map_fts_error`].
pub(crate) async fn sync_status(
    services: &FtsServices,
) -> Result<pb::FtsSyncStatusResponse, FtsSyncError> {
    let (ready, readiness_error) = match services.sync.verify_readiness().await {
        Ok(()) => (true, String::new()),
        Err(error) => (false, readiness_error_message(&error)),
    };
    let has_dead_letters = services.sync.has_dead_letters().await?;
    let stats = services.sync.outbox().stats().await?;
    Ok(pb::FtsSyncStatusResponse {
        ready,
        readiness_error,
        has_dead_letters,
        outbox: Some(outbox_stats_to_proto(stats)),
    })
}

/// Reports the read-only reindex generation summary.
pub(crate) async fn reindex_status(
    services: &FtsServices,
) -> Result<pb::FtsReindexStatusResponse, FtsSyncError> {
    let status = services.reindex.status().await?;
    Ok(reindex_status_to_proto(status))
}

/// Maps `lobe-fts-sync` errors to sanitized gRPC statuses.
///
/// Messages are fixed per error class: DSNs, API keys, SQL text, URLs, and
/// internal paths never reach the gRPC client.
pub(crate) fn map_fts_error(error: FtsSyncError) -> Status {
    match error {
        FtsSyncError::Config(_) => Status::failed_precondition("FTS sync configuration is invalid"),
        FtsSyncError::InvalidArgument(_) => Status::invalid_argument("FTS sync request is invalid"),
        FtsSyncError::Database(error) => match error {
            sqlx::Error::Configuration(_) => {
                Status::failed_precondition("FTS sync database configuration is invalid")
            }
            sqlx::Error::InvalidArgument(_) => {
                Status::invalid_argument("FTS sync database request is invalid")
            }
            sqlx::Error::PoolTimedOut
            | sqlx::Error::PoolClosed
            | sqlx::Error::Io(_)
            | sqlx::Error::Tls(_)
            | sqlx::Error::Protocol(_) => Status::unavailable("FTS sync database is unavailable"),
            _ => Status::internal("FTS sync database operation failed"),
        },
        FtsSyncError::Http(_) => Status::unavailable("FTS sync search backend is unavailable"),
        FtsSyncError::InvalidResponse(_) => {
            Status::internal("FTS sync search backend returned an invalid response")
        }
        FtsSyncError::Projection(_) => Status::internal("FTS sync document projection failed"),
        FtsSyncError::Reindex(_) => Status::internal("FTS sync reindex operation failed"),
        FtsSyncError::Io(_) => Status::internal("FTS sync filesystem operation failed"),
    }
}

fn readiness_error_message(error: &FtsSyncError) -> String {
    match error {
        FtsSyncError::Config(_) => "FTS sync capture infrastructure is not ready".to_string(),
        FtsSyncError::InvalidArgument(_) => "FTS sync readiness check was rejected".to_string(),
        FtsSyncError::Database(_) => "FTS sync capture infrastructure check failed".to_string(),
        FtsSyncError::Http(_) => "FTS sync search backend is unavailable".to_string(),
        FtsSyncError::InvalidResponse(_) => {
            "FTS sync search aliases or mappings are not ready".to_string()
        }
        FtsSyncError::Projection(_) | FtsSyncError::Reindex(_) | FtsSyncError::Io(_) => {
            "FTS sync readiness check failed".to_string()
        }
    }
}

fn count_u32(value: usize) -> u32 {
    u32::try_from(value).unwrap_or(u32::MAX)
}

fn count_u64(value: usize) -> u64 {
    u64::try_from(value).unwrap_or(u64::MAX)
}

fn drain_result_to_proto(result: DrainResult) -> pb::FtsSyncDrainResponse {
    pb::FtsSyncDrainResponse {
        claimed: count_u32(result.claimed),
        acknowledged: count_u32(result.acknowledged),
        released: count_u32(result.released),
        failed: count_u32(result.failed),
        dead: count_u32(result.dead),
        bulk_bytes: count_u64(result.bulk_bytes),
        bulk_items: count_u64(result.bulk_items),
        bulk_requests: count_u32(result.bulk_requests),
        has_more: result.has_more,
    }
}

fn outbox_stats_to_proto(stats: OutboxStats) -> pb::FtsOutboxStats {
    let entities = stats
        .entities
        .into_iter()
        .map(|(entity, item)| {
            (
                entity,
                pb::FtsOutboxEntityStats {
                    dead: item.dead,
                    expired_leases: item.expired_leases,
                    in_flight: item.in_flight,
                    oldest_ready_age_seconds: item.oldest_ready_age_seconds,
                    pending: item.pending,
                    ready: item.ready,
                    retrying: item.retrying,
                },
            )
        })
        .collect();
    pb::FtsOutboxStats {
        dead: stats.dead,
        entities,
        expired_leases: stats.expired_leases,
        high_water_revision: stats.high_water_revision,
        in_flight: stats.in_flight,
        oldest_active_revision: stats.oldest_active_revision,
        oldest_ready_age_seconds: stats.oldest_ready_age_seconds,
        pending: stats.pending,
        ready: stats.ready,
        retrying: stats.retrying,
        revision_lag: stats.revision_lag,
    }
}

fn generation_to_proto(generation: GenerationSummary) -> pb::FtsGenerationSummary {
    pb::FtsGenerationSummary {
        aliased: generation.aliased,
        index: generation.index,
        is_write_index: generation.is_write_index,
        matches_declared: generation.matches_declared,
        reindex_run_id: generation.reindex_run_id,
        schema_fingerprint: generation.schema_fingerprint,
        state: generation.state,
        superseded_by_reindex_run_id: generation.superseded_by_reindex_run_id,
        version: generation.version,
    }
}

fn entity_generation_to_proto(status: EntityGenerationStatus) -> pb::FtsEntityGenerationStatus {
    pb::FtsEntityGenerationStatus {
        action: status.action,
        alias: status.alias,
        classification: status.classification,
        declared_fingerprint: status.declared_fingerprint,
        declared_index: status.declared_index,
        declared_version: status.declared_version,
        entity: status.entity,
        generations: status
            .generations
            .into_iter()
            .map(generation_to_proto)
            .collect(),
        live: status.live.map(generation_to_proto),
    }
}

fn reindex_status_to_proto(result: ReindexStatusResult) -> pb::FtsReindexStatusResponse {
    pb::FtsReindexStatusResponse {
        entities: result
            .entities
            .into_iter()
            .map(entity_generation_to_proto)
            .collect(),
        namespace: result.namespace,
        outbox: Some(outbox_stats_to_proto(result.outbox)),
    }
}

#[cfg(test)]
mod tests {
    use tonic::Code;

    use super::*;

    #[test]
    fn claim_limit_defaults_to_baseline_and_rejects_out_of_range() {
        assert_eq!(
            validate_claim_limit(None).unwrap(),
            FTS_SEARCH_SYNC_CLAIM_LIMIT
        );
        assert_eq!(validate_claim_limit(Some(1)).unwrap(), 1);
        assert_eq!(
            validate_claim_limit(Some(FTS_SEARCH_SYNC_CLAIM_LIMIT as u32)).unwrap(),
            FTS_SEARCH_SYNC_CLAIM_LIMIT
        );
        for invalid in [Some(0), Some((FTS_SEARCH_SYNC_CLAIM_LIMIT + 1) as u32)] {
            let status = validate_claim_limit(invalid).unwrap_err();
            assert_eq!(status.code(), Code::InvalidArgument);
            assert!(status.message().contains("claim_limit"));
        }
    }

    #[test]
    fn error_mapping_is_specific_and_never_leaks_details() {
        let secret = "postgres://user:super-secret@db.local/secret-db";
        let cases = [
            (
                FtsSyncError::Config(secret.to_string()),
                Code::FailedPrecondition,
            ),
            (
                FtsSyncError::InvalidArgument(secret.to_string()),
                Code::InvalidArgument,
            ),
            (FtsSyncError::Http(secret.to_string()), Code::Unavailable),
            (
                FtsSyncError::InvalidResponse(secret.to_string()),
                Code::Internal,
            ),
            (FtsSyncError::Projection(secret.to_string()), Code::Internal),
            (FtsSyncError::Reindex(secret.to_string()), Code::Internal),
            (
                FtsSyncError::Io(std::io::Error::other(secret)),
                Code::Internal,
            ),
        ];
        for (error, expected) in cases {
            let status = map_fts_error(error);
            assert_eq!(status.code(), expected);
            assert!(!status.message().is_empty());
            assert!(!status.message().contains(secret));
            assert!(!status.message().contains('/'));
        }
    }
}
