use std::collections::HashSet;
use std::sync::Arc;
use std::time::Duration;

use serde::{Deserialize, Serialize};
use serde_json::json;
use uuid::Uuid;

use crate::config::FTS_SEARCH_SYNC_BULK_MAX_BYTES;
use crate::elasticsearch::{
    describe_bulk_failure, is_permanent_status, AliasOutcome, ElasticsearchClient,
    GenerationDescription, GenerationState,
};
use crate::entity::{parse_physical_index_name, Entity};
use crate::error::{FtsSyncError, Result};
use crate::mappings::{index_create_body, prune_document, schema_fingerprint};
use crate::outbox::{Outbox, OutboxStats};
use crate::projection::ProjectionSource;

const DEFAULT_REINDEX_BATCH_SIZE: usize = 100;
const MAX_REINDEX_BATCH_SIZE: usize = 1000;
const DEFAULT_MAX_REQUEST_RETRIES: u32 = 4;
const DEFAULT_RETRY_BASE_DELAY_MS: u64 = 500;

#[derive(Debug, Clone)]
pub struct ReindexApplyOptions {
    pub entities: Vec<Entity>,
    pub run_id: Option<Uuid>,
    pub batch_size: usize,
    pub bulk_max_bytes: usize,
    pub max_request_retries: u32,
    pub retry_base_delay: Duration,
}

impl Default for ReindexApplyOptions {
    fn default() -> Self {
        Self {
            entities: Entity::ALL.to_vec(),
            run_id: None,
            batch_size: DEFAULT_REINDEX_BATCH_SIZE,
            bulk_max_bytes: FTS_SEARCH_SYNC_BULK_MAX_BYTES,
            max_request_retries: DEFAULT_MAX_REQUEST_RETRIES,
            retry_base_delay: Duration::from_millis(DEFAULT_RETRY_BASE_DELAY_MS),
        }
    }
}

#[derive(Debug, Clone, Default)]
pub struct PromoteOptions {
    pub entities: Vec<Entity>,
    pub version: Option<u32>,
    pub generation: Option<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
pub struct EntityReindexResult {
    pub alias: String,
    pub alias_outcome: String,
    pub bulk_bytes: usize,
    pub bulk_requests: usize,
    pub entity: String,
    pub failed: usize,
    pub indexed: usize,
    pub physical_index: String,
    pub promotion_pending: bool,
    pub scanned: usize,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
pub struct ReindexApplyResult {
    pub base_revision: i64,
    pub entities: Vec<EntityReindexResult>,
    pub promotion_pending: Vec<String>,
    pub run_id: String,
    pub status: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
pub struct PromoteEntityResult {
    pub alias: String,
    pub entity: String,
    pub from: Vec<String>,
    pub outcome: String,
    pub to: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
pub struct RetireEntityResult {
    pub alias: String,
    pub already_closed: Vec<String>,
    pub blocked_by: Vec<String>,
    pub closed: Vec<String>,
    pub entity: String,
    pub kept: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
pub struct GenerationSummary {
    pub aliased: bool,
    pub index: String,
    pub is_write_index: bool,
    pub matches_declared: bool,
    pub reindex_run_id: Option<String>,
    pub schema_fingerprint: Option<String>,
    pub state: String,
    pub superseded_by_reindex_run_id: Option<String>,
    pub version: Option<u32>,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
pub struct EntityGenerationStatus {
    pub action: String,
    pub alias: String,
    pub classification: String,
    pub declared_fingerprint: String,
    pub declared_index: String,
    pub declared_version: u32,
    pub entity: String,
    pub generations: Vec<GenerationSummary>,
    pub live: Option<GenerationSummary>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ReindexStatusResult {
    pub entities: Vec<EntityGenerationStatus>,
    pub namespace: String,
    pub outbox: OutboxStats,
}

struct ReindexOperation {
    body: String,
    bytes: usize,
    document_id: String,
}

/// Full reindex and generation management over PostgreSQL + Elasticsearch.
pub struct ReindexService {
    outbox: Outbox,
    projection: Arc<dyn ProjectionSource>,
    client: Arc<ElasticsearchClient>,
}

impl ReindexService {
    pub fn new(
        outbox: Outbox,
        projection: Arc<dyn ProjectionSource>,
        client: Arc<ElasticsearchClient>,
    ) -> Self {
        Self {
            outbox,
            projection,
            client,
        }
    }

    fn validate_entities(entities: &[Entity]) -> Result<Vec<Entity>> {
        if entities.is_empty() {
            return Err(FtsSyncError::InvalidArgument(
                "at least one --entity is required".to_string(),
            ));
        }
        let mut seen = HashSet::new();
        let mut normalized = Vec::with_capacity(entities.len());
        for entity in entities {
            if seen.insert(*entity) {
                normalized.push(*entity);
            }
        }
        Ok(normalized)
    }

    /// Creates/validates a physical generation, backfills it from PostgreSQL source tables with
    /// `external_gte` external versioning at a reserved revision, and ensures its alias.
    ///
    /// The backfill scans canonical PostgreSQL tables through `ProjectionSource::build_batch`
    /// (keyset pagination ordered by `id`), not an existing Slack/search index. Alias creation is
    /// deferred until every entity in the invocation completes; an alias already serving another
    /// generation is left untouched for `promote`.
    pub async fn apply(&self, options: &ReindexApplyOptions) -> Result<ReindexApplyResult> {
        let entities = Self::validate_entities(&options.entities)?;
        if options.batch_size == 0 || options.batch_size > MAX_REINDEX_BATCH_SIZE {
            return Err(FtsSyncError::Config(format!(
                "batch_size must be between 1 and {MAX_REINDEX_BATCH_SIZE}"
            )));
        }
        if options.bulk_max_bytes == 0 || options.bulk_max_bytes > FTS_SEARCH_SYNC_BULK_MAX_BYTES {
            return Err(FtsSyncError::Config(format!(
                "bulk_max_bytes must be between 1 and {FTS_SEARCH_SYNC_BULK_MAX_BYTES}"
            )));
        }

        let run_id = options.run_id.unwrap_or_else(Uuid::new_v4);
        let explicit_run_id = options.run_id.is_some();
        let base_revision = self
            .outbox
            .reserve_revision_with_write_fence(&entities)
            .await?;
        let namespace = self.client.index_namespace().to_string();
        let mut plans = Vec::with_capacity(entities.len());

        // Phase 1: create/validate every physical generation before the backfill starts so
        // analysis capabilities fail fast.
        for entity in &entities {
            let alias = entity.alias(&namespace);
            let version = entity.schema_version();
            let physical_index = if explicit_run_id {
                entity.physical_index_name(&namespace, version, Some(run_id))
            } else {
                entity.physical_index_name(&namespace, version, None)
            };
            let body = index_create_body(*entity, run_id);
            self.client
                .ensure_index(&physical_index, &body, true)
                .await?;
            plans.push((*entity, alias, physical_index));
        }

        // Phase 2: keyset backfill from canonical PostgreSQL tables.
        let mut backfills = Vec::with_capacity(plans.len());
        for (entity, alias, physical_index) in &plans {
            let (scanned, indexed, bulk_requests, bulk_bytes) = self
                .backfill_entity(*entity, physical_index, base_revision, options)
                .await?;
            backfills.push((
                *entity,
                alias.clone(),
                physical_index.clone(),
                scanned,
                indexed,
                bulk_requests,
                bulk_bytes,
            ));
        }

        // Phase 3: ensure aliases once every backfill is complete.
        let mut results = Vec::with_capacity(backfills.len());
        let mut promotion_pending = Vec::new();
        for (entity, alias, physical_index, scanned, indexed, bulk_requests, bulk_bytes) in
            backfills
        {
            let outcome = self.client.ensure_alias(&alias, &physical_index).await?;
            let alias_outcome = match outcome {
                AliasOutcome::Created => "created",
                AliasOutcome::Existing => "existing",
                AliasOutcome::KeptOtherGeneration => "kept_other_generation",
            };
            let pending = outcome == AliasOutcome::KeptOtherGeneration;
            if pending {
                promotion_pending.push(entity.as_str().to_string());
            }
            results.push(EntityReindexResult {
                alias,
                alias_outcome: alias_outcome.to_string(),
                bulk_bytes,
                bulk_requests,
                entity: entity.as_str().to_string(),
                failed: 0,
                indexed,
                physical_index,
                promotion_pending: pending,
                scanned,
            });
        }

        Ok(ReindexApplyResult {
            base_revision,
            entities: results,
            promotion_pending,
            run_id: run_id.to_string(),
            status: "ready_for_incremental_sync".to_string(),
        })
    }

    async fn backfill_entity(
        &self,
        entity: Entity,
        physical_index: &str,
        revision: i64,
        options: &ReindexApplyOptions,
    ) -> Result<(usize, usize, usize, usize)> {
        let mut after_id: Option<String> = None;
        let mut scanned = 0usize;
        let mut indexed = 0usize;
        let mut bulk_requests = 0usize;
        let mut bulk_bytes = 0usize;
        let mut pending: Vec<ReindexOperation> = Vec::new();
        let mut pending_bytes = 0usize;

        loop {
            let documents = self
                .projection
                .build_batch(entity, after_id.as_deref(), options.batch_size)
                .await?;
            if documents.is_empty() {
                break;
            }
            let last_id = documents
                .last()
                .map(|document| document.id.clone())
                .expect("non-empty batch");
            let batch_len = documents.len();
            for document in documents {
                let projected = prune_document(entity, &document.source);
                let metadata = json!({
                    "index": {
                        "_id": document.id,
                        "_index": physical_index,
                        "version": revision,
                        "version_type": "external_gte",
                    }
                });
                let metadata_line = serde_json::to_string(&metadata)
                    .map_err(|error| FtsSyncError::Projection(error.to_string()))?;
                let document_line = serde_json::to_string(&projected)
                    .map_err(|error| FtsSyncError::Projection(error.to_string()))?;
                let body = format!("{metadata_line}\n{document_line}\n");
                let bytes = body.len();
                if bytes > options.bulk_max_bytes {
                    return Err(FtsSyncError::Reindex(format!(
                        "FTS search document {} is {bytes} bytes and exceeds the {}-byte bulk limit",
                        document.id, options.bulk_max_bytes
                    )));
                }
                if !pending.is_empty() && pending_bytes + bytes > options.bulk_max_bytes {
                    let operations = std::mem::take(&mut pending);
                    pending_bytes = 0;
                    let (accepted, attempts, bytes_sent) =
                        self.send_bulk(entity, operations, options).await?;
                    indexed += accepted;
                    bulk_requests += attempts;
                    bulk_bytes += bytes_sent;
                }
                pending_bytes += bytes;
                pending.push(ReindexOperation {
                    body,
                    bytes,
                    document_id: document.id,
                });
            }
            scanned += batch_len;
            after_id = Some(last_id);
            if batch_len < options.batch_size {
                break;
            }
        }

        if !pending.is_empty() {
            let operations = std::mem::take(&mut pending);
            let (accepted, attempts, bytes_sent) =
                self.send_bulk(entity, operations, options).await?;
            indexed += accepted;
            bulk_requests += attempts;
            bulk_bytes += bytes_sent;
        }
        Ok((scanned, indexed, bulk_requests, bulk_bytes))
    }

    async fn send_bulk(
        &self,
        entity: Entity,
        mut pending: Vec<ReindexOperation>,
        options: &ReindexApplyOptions,
    ) -> Result<(usize, usize, usize)> {
        let mut indexed = 0usize;
        let mut attempt: u32 = 0;
        let mut attempts = 0usize;
        let mut bytes_sent = 0usize;
        loop {
            attempts += 1;
            let mut body = String::with_capacity(pending.iter().map(|op| op.bytes).sum());
            for operation in &pending {
                body.push_str(&operation.body);
            }
            bytes_sent += body.len();
            match self.client.bulk(&body).await {
                Err(error) => {
                    if attempt >= options.max_request_retries {
                        return Err(error);
                    }
                    tokio::time::sleep(retry_delay(options, attempt)).await;
                    attempt += 1;
                }
                Ok(response) => {
                    if response.items.len() != pending.len() {
                        if attempt >= options.max_request_retries {
                            return Err(FtsSyncError::InvalidResponse(format!(
                                "Elasticsearch bulk returned {} items for {} operations",
                                response.items.len(),
                                pending.len()
                            )));
                        }
                        tokio::time::sleep(retry_delay(options, attempt)).await;
                        attempt += 1;
                        continue;
                    }
                    let mut retry_operations = Vec::new();
                    for (operation, item) in pending.into_iter().zip(response.items) {
                        let outcome = item.index;
                        if (200..300).contains(&outcome.status) || outcome.status == 409 {
                            indexed += 1;
                        } else if is_permanent_status(outcome.status) {
                            return Err(FtsSyncError::Reindex(format!(
                                "{entity}: document {} failed: {}",
                                operation.document_id,
                                describe_bulk_failure(&outcome)
                            )));
                        } else {
                            retry_operations.push(operation);
                        }
                    }
                    if retry_operations.is_empty() {
                        return Ok((indexed, attempts, bytes_sent));
                    }
                    if attempt >= options.max_request_retries {
                        return Err(FtsSyncError::Reindex(format!(
                            "{entity}: {} documents failed after {} retries",
                            retry_operations.len(),
                            options.max_request_retries
                        )));
                    }
                    tokio::time::sleep(retry_delay(options, attempt)).await;
                    attempt += 1;
                    pending = retry_operations;
                }
            }
        }
    }

    /// Atomically moves an entity alias to a validated generation once the entity's outbox is idle.
    pub async fn promote(&self, options: &PromoteOptions) -> Result<Vec<PromoteEntityResult>> {
        let entities = Self::validate_entities(&options.entities)?;
        if options.generation.is_some() && options.version.is_some() {
            return Err(FtsSyncError::InvalidArgument(
                "--generation and --version cannot be combined".to_string(),
            ));
        }
        let namespace = self.client.index_namespace().to_string();
        let mut results = Vec::with_capacity(entities.len());
        for entity in entities {
            let alias = entity.alias(&namespace);
            let generations = self.client.describe_generations(&alias).await?;
            let requested_version = options.version.unwrap_or_else(|| entity.schema_version());
            let version_targets: Vec<&GenerationDescription> = generations
                .iter()
                .filter(|generation| generation.version == Some(requested_version))
                .collect();
            let target = match &options.generation {
                Some(index) => generations
                    .iter()
                    .find(|generation| &generation.index == index)
                    .ok_or_else(|| {
                        FtsSyncError::Reindex(format!(
                            "No generation {index} exists for {alias}; run --apply first"
                        ))
                    })?,
                None => match version_targets.len() {
                    1 => version_targets[0],
                    0 => {
                        return Err(FtsSyncError::Reindex(format!(
                            "No v{requested_version} generation exists for {alias}; run --apply first"
                        )))
                    },
                    _ => {
                        return Err(FtsSyncError::Reindex(format!(
                            "Multiple v{requested_version} generations exist for {alias}; choose one with --generation=<exact-index>"
                        )))
                    },
                },
            };
            let target_version = match (&options.generation, options.version) {
                (Some(_), None) => target.version,
                _ => Some(requested_version),
            };
            if target.version != target_version {
                return Err(FtsSyncError::Reindex(format!(
                    "{} implements {}, not the requested {}",
                    target.index,
                    target
                        .version
                        .map(|version| format!("v{version}"))
                        .unwrap_or_else(|| "unknown".to_string()),
                    target_version
                        .map(|version| format!("v{version}"))
                        .unwrap_or_else(|| "unknown".to_string())
                )));
            }
            if target.state != GenerationState::Open {
                return Err(FtsSyncError::Reindex(format!(
                    "{} is closed (being retired) and cannot be promoted",
                    target.index
                )));
            }
            if target_version == Some(entity.schema_version()) {
                if target.schema_version != Some(entity.schema_version()) {
                    return Err(FtsSyncError::Reindex(format!(
                        "{} was not built from the declared v{} mapping; rebuild it before promoting",
                        target.index,
                        entity.schema_version()
                    )));
                }
                if let Some(fingerprint) = &target.schema_fingerprint {
                    if fingerprint != &schema_fingerprint(entity) {
                        return Err(FtsSyncError::Reindex(format!(
                            "{} was not built from the declared v{} mapping; rebuild it before promoting",
                            target.index,
                            entity.schema_version()
                        )));
                    }
                }
            }
            let stats = self.outbox.entity_stats(entity).await?;
            let pending_work = stats.pending + stats.retrying + stats.in_flight;
            if stats.dead > 0 || pending_work > 0 {
                return Err(FtsSyncError::Reindex(format!(
                    "{}: Outbox is not idle (pending={}, retrying={}, inFlight={}, dead={}); let fts-search:sync drain before promoting",
                    target.index, stats.pending, stats.retrying, stats.in_flight, stats.dead
                )));
            }
            let live = generations
                .iter()
                .find(|generation| generation.aliased && generation.is_write_index);
            if live.map(|generation| generation.index.as_str()) == Some(target.index.as_str()) {
                results.push(PromoteEntityResult {
                    alias,
                    entity: entity.as_str().to_string(),
                    from: Vec::new(),
                    outcome: "already_live".to_string(),
                    to: target.index.clone(),
                });
                continue;
            }
            let target_run_id = target.reindex_run_id.ok_or_else(|| {
                FtsSyncError::Reindex(format!(
                    "{} carries no managed reindex identity and cannot be promoted",
                    target.index
                ))
            })?;
            let from: Vec<String> = generations
                .iter()
                .filter(|generation| generation.aliased)
                .map(|generation| generation.index.clone())
                .collect();
            for previous in &from {
                if previous != &target.index {
                    self.client
                        .mark_generation_superseded(previous, &target_run_id.to_string())
                        .await?;
                }
            }
            self.client
                .promote_alias(&alias, &from, &target.index)
                .await?;
            results.push(PromoteEntityResult {
                alias,
                entity: entity.as_str().to_string(),
                from,
                outcome: "promoted".to_string(),
                to: target.index.clone(),
            });
        }
        Ok(results)
    }

    /// Closes detached older/superseded generations after the declared generation is live.
    pub async fn retire(&self, entities: &[Entity]) -> Result<Vec<RetireEntityResult>> {
        let entities = Self::validate_entities(entities)?;
        let namespace = self.client.index_namespace().to_string();
        let mut results = Vec::with_capacity(entities.len());
        for entity in entities {
            let alias = entity.alias(&namespace);
            let generations = self.client.describe_generations(&alias).await?;
            let live = generations
                .iter()
                .find(|generation| generation.aliased && generation.is_write_index)
                .ok_or_else(|| {
                    FtsSyncError::Reindex(format!(
                        "{alias} has no live generation; nothing is safe to retire"
                    ))
                })?;
            let live_version = live.version.ok_or_else(|| {
                FtsSyncError::Reindex(format!("{} carries no managed schema version", live.index))
            })?;
            let declared = entity.schema_version();
            let matches_declared = live_version == declared
                && live.schema_version == Some(declared)
                && live
                    .schema_fingerprint
                    .as_deref()
                    .map(|fingerprint| fingerprint == schema_fingerprint(entity))
                    .unwrap_or(true);
            if !matches_declared {
                return Err(FtsSyncError::Reindex(format!(
                    "{alias} does not serve the declared v{declared} generation; retire only after the declared generation is promoted"
                )));
            }
            let mut closed = Vec::new();
            let mut already_closed = Vec::new();
            let mut blocked_by = Vec::new();
            for candidate in generations
                .iter()
                .filter(|generation| !generation.aliased && generation.index != live.index)
            {
                if parse_physical_index_name(&alias, &candidate.index).is_none()
                    || candidate.reindex_run_id.is_none()
                    || candidate.version.is_none()
                {
                    blocked_by.push(format!(
                        "{} has no known managed reindex identity",
                        candidate.index
                    ));
                    continue;
                }
                let superseded_by_live = live.reindex_run_id.map(|run_id| run_id.to_string())
                    == candidate.superseded_by_reindex_run_id;
                let eligible = candidate.version.map(|v| v < live_version).unwrap_or(false)
                    || (candidate.version == Some(live_version) && superseded_by_live);
                if !eligible {
                    blocked_by.push(format!(
                        "{} is neither older than the live generation nor marked as superseded by it",
                        candidate.index
                    ));
                    continue;
                }
                match candidate.state {
                    GenerationState::Open => {
                        self.client.close_index(&candidate.index).await?;
                        closed.push(candidate.index.clone());
                    }
                    GenerationState::Closed => already_closed.push(candidate.index.clone()),
                }
            }
            results.push(RetireEntityResult {
                alias,
                already_closed,
                blocked_by,
                closed,
                entity: entity.as_str().to_string(),
                kept: live.index.clone(),
            });
        }
        Ok(results)
    }

    /// Reports declared generation state and live aliases without mutating Elasticsearch.
    pub async fn status(&self) -> Result<ReindexStatusResult> {
        let namespace = self.client.index_namespace().to_string();
        let mut entities = Vec::new();
        for entity in Entity::ALL {
            let alias = entity.alias(&namespace);
            let generations = self.client.describe_generations(&alias).await?;
            let declared_version = entity.schema_version();
            let declared_fingerprint = schema_fingerprint(entity);
            let declared_index = entity.physical_index_name(&namespace, declared_version, None);
            let summaries: Vec<GenerationSummary> = generations
                .iter()
                .map(|generation| {
                    generation_summary(generation, declared_version, &declared_fingerprint)
                })
                .collect();
            let live = generations
                .iter()
                .find(|generation| generation.aliased && generation.is_write_index)
                .map(|generation| {
                    generation_summary(generation, declared_version, &declared_fingerprint)
                });
            let classification = match &live {
                None => "missing".to_string(),
                Some(summary) if summary.reindex_run_id.is_none() => "unmanaged".to_string(),
                Some(summary) => match summary.version {
                    None => "unmanaged".to_string(),
                    Some(version) if version > declared_version => "rollback_required".to_string(),
                    Some(version) if version < declared_version => "upgrade_available".to_string(),
                    Some(_) if !summary.matches_declared => "drift".to_string(),
                    Some(_) => "in_sync".to_string(),
                },
            };
            let action = match classification.as_str() {
                "missing" => format!(
                    "Run reindex apply --entity={} to build {declared_index} and create {alias}",
                    entity.as_str()
                ),
                "in_sync" => "No action required".to_string(),
                "upgrade_available" => format!(
                    "Run reindex apply --entity={} then reindex promote --entity={}",
                    entity.as_str(),
                    entity.as_str()
                ),
                "drift" => "Rebuild the generation: bump the schema version or reindex --run-id"
                    .to_string(),
                "rollback_required" => {
                    "Deploy matching code or promote the declared generation".to_string()
                }
                _ => "Inspect the live generation before changing aliases".to_string(),
            };
            entities.push(EntityGenerationStatus {
                action,
                alias,
                classification,
                declared_fingerprint,
                declared_index,
                declared_version,
                entity: entity.as_str().to_string(),
                generations: summaries,
                live,
            });
        }
        Ok(ReindexStatusResult {
            entities,
            namespace,
            outbox: self.outbox.stats().await?,
        })
    }
}

fn generation_summary(
    generation: &GenerationDescription,
    declared_version: u32,
    declared_fingerprint: &str,
) -> GenerationSummary {
    let matches_declared = generation.version == Some(declared_version)
        && generation.schema_version == Some(declared_version)
        && generation
            .schema_fingerprint
            .as_deref()
            .map(|fingerprint| fingerprint == declared_fingerprint)
            .unwrap_or(true);
    GenerationSummary {
        aliased: generation.aliased,
        index: generation.index.clone(),
        is_write_index: generation.is_write_index,
        matches_declared,
        reindex_run_id: generation.reindex_run_id.map(|run_id| run_id.to_string()),
        schema_fingerprint: generation.schema_fingerprint.clone(),
        state: match generation.state {
            GenerationState::Open => "open".to_string(),
            GenerationState::Closed => "closed".to_string(),
        },
        superseded_by_reindex_run_id: generation.superseded_by_reindex_run_id.clone(),
        version: generation.version,
    }
}

fn retry_delay(options: &ReindexApplyOptions, attempt: u32) -> Duration {
    if options.retry_base_delay.is_zero() {
        return Duration::ZERO;
    }
    let factor = 1u32 << attempt.min(20);
    options.retry_base_delay.saturating_mul(factor)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::mappings::{find_schema_mismatch, SchemaMismatch};

    #[test]
    fn retry_delay_doubles_and_respects_zero_base() {
        let mut options = ReindexApplyOptions {
            retry_base_delay: Duration::from_millis(10),
            ..ReindexApplyOptions::default()
        };
        assert_eq!(retry_delay(&options, 0), Duration::from_millis(10));
        assert_eq!(retry_delay(&options, 2), Duration::from_millis(40));
        options.retry_base_delay = Duration::ZERO;
        assert_eq!(retry_delay(&options, 3), Duration::ZERO);
    }

    #[test]
    fn validates_entity_lists() {
        assert!(ReindexService::validate_entities(&[]).is_err());
        let normalized =
            ReindexService::validate_entities(&[Entity::Agents, Entity::Topics, Entity::Agents])
                .unwrap();
        assert_eq!(normalized, vec![Entity::Agents, Entity::Topics]);
    }

    #[test]
    fn schema_mismatch_imports_are_available() {
        let meta = json!({"schema_version": 2usize});
        assert!(matches!(
            find_schema_mismatch(Entity::Agents, &meta),
            Some(SchemaMismatch::Version {
                actual: 2,
                expected: 1
            })
        ));
    }
}
