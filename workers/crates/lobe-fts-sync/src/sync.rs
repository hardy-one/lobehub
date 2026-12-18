use std::collections::{HashMap, HashSet};
use std::sync::Arc;
use std::time::{Duration, Instant};

use serde::{Deserialize, Serialize};
use serde_json::{json, Value};
use tokio::task::JoinSet;

use crate::config::SyncConfig;
use crate::elasticsearch::{
    describe_bulk_failure, is_permanent_status, BulkItemOutcome, BulkResponse, ElasticsearchClient,
};
use crate::entity::Entity;
use crate::error::{FtsSyncError, Result};
use crate::outbox::{Failure, Outbox, Work};
use crate::projection::ProjectionSource;

/// Outcome classification for one bulk request sample.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum BulkRequestResult {
    ItemError,
    Mixed,
    RequestError,
    ResponseError,
    Success,
}

/// Per-entity summary inside a bulk request sample.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct BulkEntitySample {
    pub bytes: usize,
    pub items: usize,
    pub result: BulkRequestResult,
}

/// Bounded telemetry sample for one Elasticsearch bulk request.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct BulkRequestSample {
    pub bytes: usize,
    pub duration_ms: u64,
    pub entities: HashMap<String, BulkEntitySample>,
    pub items: usize,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub message_tombstone_items: Option<usize>,
    pub result: BulkRequestResult,
}

/// Result of one `drain_once` pass.
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct DrainResult {
    pub acknowledged: usize,
    pub bulk_bytes: usize,
    pub bulk_items: usize,
    pub bulk_requests: usize,
    pub bulk_request_samples: Vec<BulkRequestSample>,
    pub claimed: usize,
    pub dead: usize,
    pub failed: usize,
    pub has_more: bool,
    pub released: usize,
}

impl DrainResult {
    pub fn message_tombstone_items(&self) -> usize {
        self.bulk_request_samples
            .iter()
            .filter_map(|sample| sample.message_tombstone_items)
            .sum()
    }
}

fn work_key(work: &Work) -> String {
    format!("{}:{}:{}", work.entity, work.document_id, work.revision)
}

fn source_key(entity: &str, document_id: &str) -> String {
    format!("{entity}:{document_id}")
}

fn is_retired_generation_item(item: &BulkItemOutcome) -> bool {
    matches!(
        item.error
            .as_ref()
            .and_then(|error| error.error_type.as_deref()),
        Some("index_not_found_exception") | Some("index_closed_exception")
    )
}

fn is_accepted_item(item: &BulkItemOutcome) -> bool {
    (200..300).contains(&item.status) || item.status == 409
}

fn prune_to_fields(source: &Value, fields: &HashSet<String>) -> Value {
    match source.as_object() {
        Some(map) => Value::Object(
            map.iter()
                .filter(|(field, _)| fields.contains(field.as_str()))
                .map(|(field, value)| (field.clone(), value.clone()))
                .collect(),
        ),
        None => source.clone(),
    }
}

#[derive(Debug)]
struct WorkProgress {
    accepted: usize,
    remaining: usize,
    retired_failures: Vec<BulkItemOutcome>,
}

#[derive(Debug)]
struct BulkOperation {
    body: String,
    bytes: usize,
    key: String,
    entity: String,
    message_tombstone: bool,
}

#[derive(Debug)]
struct GroupOutcome {
    operations: Vec<BulkOperation>,
    request_bytes: usize,
    duration: Duration,
    response: Result<BulkResponse>,
}

struct DrainState {
    order: Vec<String>,
    unsettled: HashMap<String, Work>,
    entities: HashMap<String, Entity>,
    sources: HashMap<String, Value>,
    targets_by_entity: HashMap<Entity, Vec<String>>,
    fields_by_index: HashMap<String, HashSet<String>>,
    progress: HashMap<String, WorkProgress>,
    acknowledged: Vec<Work>,
    failures: Vec<Failure>,
}

impl DrainState {
    fn new(works: Vec<Work>) -> Self {
        let mut order = Vec::with_capacity(works.len());
        let mut unsettled = HashMap::with_capacity(works.len());
        let mut entities = HashMap::with_capacity(works.len());
        for work in works {
            let key = work_key(&work);
            order.push(key.clone());
            if let Ok(entity) = work.entity.parse::<Entity>() {
                entities.insert(key.clone(), entity);
            }
            unsettled.insert(key, work);
        }
        Self {
            order,
            unsettled,
            entities,
            sources: HashMap::new(),
            targets_by_entity: HashMap::new(),
            fields_by_index: HashMap::new(),
            progress: HashMap::new(),
            acknowledged: Vec::new(),
            failures: Vec::new(),
        }
    }

    fn settle_failure(&mut self, key: &str, error: String, permanent: bool) {
        if let Some(work) = self.unsettled.remove(key) {
            self.progress.remove(key);
            self.failures.push(Failure {
                work,
                error,
                permanent,
            });
        }
    }

    fn settle_ack(&mut self, key: &str) {
        if let Some(work) = self.unsettled.remove(key) {
            self.progress.remove(key);
            self.acknowledged.push(work);
        }
    }
}

#[derive(Default)]
struct EntityAccumulator {
    actions: usize,
    bytes: usize,
    failed: usize,
    items: usize,
}

fn summarize_entities(
    operations: &[BulkOperation],
    overall: BulkRequestResult,
    failed_work_keys: Option<&HashSet<String>>,
) -> HashMap<String, BulkEntitySample> {
    let mut accumulators: HashMap<String, EntityAccumulator> = HashMap::new();
    for operation in operations {
        let entry = accumulators.entry(operation.entity.clone()).or_default();
        entry.actions += 1;
        entry.bytes += operation.bytes;
        entry.items += 1;
        if let Some(failed) = failed_work_keys {
            if failed.contains(&operation.key) {
                entry.failed += 1;
            }
        }
    }
    accumulators
        .into_iter()
        .map(|(entity, accumulator)| {
            let result = match failed_work_keys {
                None => overall,
                Some(_) if accumulator.failed == 0 => BulkRequestResult::Success,
                Some(_) if accumulator.failed == accumulator.actions => {
                    BulkRequestResult::ItemError
                }
                Some(_) => BulkRequestResult::Mixed,
            };
            (
                entity,
                BulkEntitySample {
                    bytes: accumulator.bytes,
                    items: accumulator.items,
                    result,
                },
            )
        })
        .collect()
}

fn build_operations(
    work: &Work,
    targets: &[String],
    source: &Value,
    fields_by_index: &HashMap<String, HashSet<String>>,
) -> Result<Vec<BulkOperation>> {
    let key = work_key(work);
    let message_tombstone = work.entity == "messages"
        && source
            .get("fts_search_sync_deleted")
            .and_then(Value::as_bool)
            == Some(true);
    let mut operations = Vec::with_capacity(targets.len());
    for target in targets {
        let projected = match fields_by_index.get(target) {
            Some(fields) => prune_to_fields(source, fields),
            None => source.clone(),
        };
        let metadata = json!({
            "index": {
                "_id": work.document_id,
                "_index": target,
                "version": work.revision,
                "version_type": "external",
            }
        });
        let metadata_line = serde_json::to_string(&metadata)
            .map_err(|error| FtsSyncError::Projection(error.to_string()))?;
        let document_line = serde_json::to_string(&projected)
            .map_err(|error| FtsSyncError::Projection(error.to_string()))?;
        let body = format!("{metadata_line}\n{document_line}\n");
        let bytes = body.len();
        operations.push(BulkOperation {
            body,
            bytes,
            key: key.clone(),
            entity: work.entity.clone(),
            message_tombstone,
        });
    }
    Ok(operations)
}

/// PostgreSQL projection → byte-aware Elasticsearch bulk drain.
pub struct SyncService {
    config: SyncConfig,
    outbox: Outbox,
    projection: Arc<dyn ProjectionSource>,
    client: Arc<ElasticsearchClient>,
}

impl SyncService {
    pub fn new(
        config: SyncConfig,
        outbox: Outbox,
        projection: Arc<dyn ProjectionSource>,
        client: Arc<ElasticsearchClient>,
    ) -> Result<Self> {
        config.validate()?;
        Ok(Self {
            config,
            outbox,
            projection,
            client,
        })
    }

    pub fn config(&self) -> &SyncConfig {
        &self.config
    }

    pub fn outbox(&self) -> &Outbox {
        &self.outbox
    }

    pub fn client(&self) -> &Arc<ElasticsearchClient> {
        &self.client
    }

    pub async fn has_dead_letters(&self) -> Result<bool> {
        self.outbox.has_dead_letters().await
    }

    /// Fails closed unless capture infrastructure is installed and every entity alias is a
    /// writable generation carrying the boolean tombstone mapping.
    pub async fn verify_readiness(&self) -> Result<()> {
        self.outbox.assert_capture_infrastructure().await?;
        self.client.assert_sync_aliases(&Entity::ALL).await?;
        Ok(())
    }

    /// Claims up to `claim_limit` outbox rows (capped at 100) and drains them.
    pub async fn drain_once(&self, claim_limit: usize) -> Result<DrainResult> {
        let works = self.outbox.claim(claim_limit).await?;
        if works.is_empty() {
            return Ok(DrainResult {
                has_more: self.outbox.has_actionable_work().await?,
                ..DrainResult::default()
            });
        }
        let mut result = DrainResult {
            claimed: works.len(),
            ..DrainResult::default()
        };
        let mut state = DrainState::new(works);
        let outcome = self.process_works(&mut state, &mut result).await;

        let remaining: Vec<Work> = state.unsettled.values().cloned().collect();
        result.released = remaining.len();
        let release_result = self.outbox.release_many(&remaining).await;
        outcome?;
        release_result?;
        result.has_more = self.outbox.has_actionable_work().await?;
        Ok(result)
    }

    async fn settle_acks(&self, state: &mut DrainState, result: &mut DrainResult) -> Result<()> {
        if state.acknowledged.is_empty() {
            return Ok(());
        }
        let acknowledged = std::mem::take(&mut state.acknowledged);
        let deleted = self.outbox.acknowledge_many(&acknowledged).await?;
        result.acknowledged += deleted as usize;
        Ok(())
    }

    async fn settle_failures(
        &self,
        state: &mut DrainState,
        result: &mut DrainResult,
        stopped: &mut bool,
    ) -> Result<()> {
        if state.failures.is_empty() {
            return Ok(());
        }
        let failures = std::mem::take(&mut state.failures);
        let fail_result = self.outbox.fail_many(&failures).await?;
        result.failed += failures.len();
        result.dead += fail_result.dead as usize;
        if fail_result.dead > 0 {
            *stopped = true;
        }
        Ok(())
    }

    async fn fail_unsettled(
        &self,
        state: &mut DrainState,
        result: &mut DrainResult,
        stopped: &mut bool,
        error: String,
        permanent: bool,
    ) -> Result<()> {
        let keys = state.unsettled.keys().cloned().collect::<Vec<_>>();
        for key in keys {
            state.settle_failure(&key, error.clone(), permanent);
        }
        self.settle_failures(state, result, stopped).await
    }

    async fn fail_entity_unsettled(
        &self,
        state: &mut DrainState,
        result: &mut DrainResult,
        stopped: &mut bool,
        entity: Entity,
        error: String,
        permanent: bool,
    ) -> Result<()> {
        let keys: Vec<String> = state
            .unsettled
            .keys()
            .filter(|key| state.entities.get(*key) == Some(&entity))
            .cloned()
            .collect();
        for key in keys {
            state.settle_failure(&key, error.clone(), permanent);
        }
        self.settle_failures(state, result, stopped).await
    }

    async fn process_works(&self, state: &mut DrainState, result: &mut DrainResult) -> Result<()> {
        let mut stopped = false;

        // 1. Unsupported entity names fail permanently.
        let unsupported_keys: Vec<String> = state
            .order
            .iter()
            .filter(|key| state.unsettled.contains_key(*key) && !state.entities.contains_key(*key))
            .cloned()
            .collect();
        for key in unsupported_keys {
            if let Some(work) = state.unsettled.get(&key) {
                let message = format!("Unsupported full-text search sync entity: {}", work.entity);
                state.settle_failure(&key, message, true);
            }
        }
        self.settle_failures(state, result, &mut stopped).await?;

        // 2. Project documents per entity in bounded chunks.
        if !stopped {
            let projection_chunk_limit = self.config.projection_batch_size;
            let mut sources: HashMap<String, Value> = HashMap::new();
            'projections: for entity in Entity::ALL {
                if stopped {
                    break;
                }
                let entity_keys: Vec<String> = state
                    .order
                    .iter()
                    .filter(|key| {
                        state.unsettled.contains_key(*key)
                            && state.entities.get(*key) == Some(&entity)
                    })
                    .cloned()
                    .collect();
                for chunk in entity_keys.chunks(projection_chunk_limit) {
                    let ids: Vec<String> = chunk
                        .iter()
                        .filter_map(|key| {
                            state
                                .unsettled
                                .get(key)
                                .map(|work| work.document_id.clone())
                        })
                        .collect();
                    match self.projection.build_by_ids(entity, &ids).await {
                        Ok(documents) => {
                            for document in documents {
                                sources.insert(
                                    source_key(entity.as_str(), &document.id),
                                    document.source,
                                );
                            }
                        }
                        Err(error) => {
                            for key in chunk {
                                state.settle_failure(key, error.to_string(), false);
                            }
                            self.settle_failures(state, result, &mut stopped).await?;
                            if stopped {
                                break 'projections;
                            }
                        }
                    }
                }
            }
            state.sources = sources;
        }

        // 3. Resolve live generation targets and mapped fields per entity once per drain.
        if !stopped {
            let pending_entities: Vec<Entity> = Entity::ALL
                .into_iter()
                .filter(|entity| {
                    state.order.iter().any(|key| {
                        state.unsettled.contains_key(key) && state.entities.get(key) == Some(entity)
                    })
                })
                .collect();
            if !pending_entities.is_empty() {
                let namespace = self.client.index_namespace().to_string();
                let mut alias_entities: HashMap<String, Entity> = HashMap::new();
                for entity in &pending_entities {
                    alias_entities.insert(entity.alias(&namespace), *entity);
                }
                let aliases: Vec<String> = alias_entities.keys().cloned().collect();
                match self.client.get_generation_targets(&aliases).await {
                    Err(error) => {
                        self.fail_unsettled(state, result, &mut stopped, error.to_string(), false)
                            .await?;
                    }
                    Ok(targets) => {
                        let mut targets_by_entity = HashMap::new();
                        let mut missing_alias = None;
                        for (alias, entity) in &alias_entities {
                            match targets.get(alias) {
                                Some(entity_targets) if !entity_targets.is_empty() => {
                                    targets_by_entity.insert(*entity, entity_targets.clone());
                                }
                                _ => {
                                    missing_alias = Some(alias.clone());
                                    break;
                                }
                            }
                        }
                        if let Some(alias) = missing_alias {
                            self.fail_unsettled(
                                state,
                                result,
                                &mut stopped,
                                format!(
                                    "Elasticsearch returned no generation targets for alias {alias}"
                                ),
                                false,
                            )
                            .await?;
                        } else {
                            let mut entities_by_index: HashMap<String, Entity> = HashMap::new();
                            for (entity, indexes) in &targets_by_entity {
                                for index in indexes {
                                    entities_by_index.insert(index.clone(), *entity);
                                }
                            }
                            match self.client.get_index_fields(&entities_by_index).await {
                                Err(error) => {
                                    self.fail_unsettled(
                                        state,
                                        result,
                                        &mut stopped,
                                        error.to_string(),
                                        false,
                                    )
                                    .await?;
                                }
                                Ok(fields_result) => {
                                    let mut messages_by_entity: HashMap<Entity, Vec<String>> =
                                        HashMap::new();
                                    for incompatibility in &fields_result.incompatibilities {
                                        messages_by_entity
                                            .entry(incompatibility.entity)
                                            .or_default()
                                            .push(incompatibility.message.clone());
                                    }
                                    for (entity, messages) in messages_by_entity {
                                        self.fail_entity_unsettled(
                                            state,
                                            result,
                                            &mut stopped,
                                            entity,
                                            messages.join(" "),
                                            true,
                                        )
                                        .await?;
                                    }
                                    if !stopped {
                                        let mut missing_index = None;
                                        for index in entities_by_index.keys() {
                                            if !fields_result.fields_by_index.contains_key(index) {
                                                missing_index = Some(index.clone());
                                                break;
                                            }
                                        }
                                        if let Some(index) = missing_index {
                                            self.fail_unsettled(
                                                state,
                                                result,
                                                &mut stopped,
                                                format!(
                                                    "Elasticsearch returned no mapped fields for index {index}"
                                                ),
                                                false,
                                            )
                                            .await?;
                                        } else {
                                            for (index, fields) in &fields_result.fields_by_index {
                                                state.fields_by_index.insert(
                                                    index.clone(),
                                                    fields.iter().cloned().collect(),
                                                );
                                            }
                                            state.targets_by_entity = targets_by_entity;
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }

        // 4. Pack byte-bounded bulk requests and dispatch at most max_concurrent_bulk_requests
        //    in flight, while respecting the soft per-drain request budget.
        if stopped {
            return Ok(());
        }
        let mut join_set: JoinSet<GroupOutcome> = JoinSet::new();
        let mut current_operations: Vec<BulkOperation> = Vec::new();
        let mut current_bytes = 0usize;
        let mut flushed_requests = 0usize;
        let keys = state.order.clone();

        'works: for key in keys {
            if stopped {
                break;
            }
            if !state.unsettled.contains_key(&key) {
                continue;
            }
            while let Some(joined) = join_set.try_join_next() {
                let outcome = joined.map_err(|error| {
                    FtsSyncError::Http(format!("bulk request task failed: {error}"))
                })?;
                self.process_group_outcome(outcome, state, result, &mut stopped)
                    .await?;
                if stopped {
                    break;
                }
            }
            if stopped {
                break;
            }
            if flushed_requests >= self.config.max_bulk_requests_per_drain {
                self.flush_current(
                    &mut current_operations,
                    &mut current_bytes,
                    &mut flushed_requests,
                    &mut join_set,
                    state,
                    result,
                    &mut stopped,
                )
                .await?;
                break;
            }

            let Some(work) = state.unsettled.get(&key).cloned() else {
                continue;
            };
            let Some(entity) = state.entities.get(&key).copied() else {
                continue;
            };
            let Some(targets) = state.targets_by_entity.get(&entity).cloned() else {
                continue;
            };
            let source = state
                .sources
                .get(&source_key(&work.entity, &work.document_id))
                .cloned()
                .unwrap_or_else(|| {
                    json!({
                        "id": work.document_id,
                        "fts_search_sync_deleted": true,
                    })
                });
            let operations = build_operations(&work, &targets, &source, &state.fields_by_index)?;

            if let Some(oversized) = operations
                .iter()
                .find(|operation| operation.bytes > self.config.bulk_max_bytes)
            {
                let message = format!(
                    "Full-text search document generation is {} bytes and exceeds the {}-byte bulk limit",
                    oversized.bytes, self.config.bulk_max_bytes
                );
                state.settle_failure(&key, message, true);
                self.settle_failures(state, result, &mut stopped).await?;
                if stopped {
                    break;
                }
                continue;
            }

            state.progress.insert(
                key.clone(),
                WorkProgress {
                    accepted: 0,
                    remaining: operations.len(),
                    retired_failures: Vec::new(),
                },
            );
            let mut work_started = false;
            for operation in operations {
                if !current_operations.is_empty()
                    && current_bytes + operation.bytes > self.config.bulk_max_bytes
                {
                    self.flush_current(
                        &mut current_operations,
                        &mut current_bytes,
                        &mut flushed_requests,
                        &mut join_set,
                        state,
                        result,
                        &mut stopped,
                    )
                    .await?;
                    if stopped {
                        break 'works;
                    }
                    if !work_started && flushed_requests >= self.config.max_bulk_requests_per_drain
                    {
                        break 'works;
                    }
                }
                current_bytes += operation.bytes;
                current_operations.push(operation);
                work_started = true;
            }
        }

        if !stopped && !current_operations.is_empty() {
            self.flush_current(
                &mut current_operations,
                &mut current_bytes,
                &mut flushed_requests,
                &mut join_set,
                state,
                result,
                &mut stopped,
            )
            .await?;
        }
        while let Some(joined) = join_set.join_next().await {
            let outcome = joined.map_err(|error| {
                FtsSyncError::Http(format!("bulk request task failed: {error}"))
            })?;
            self.process_group_outcome(outcome, state, result, &mut stopped)
                .await?;
        }
        Ok(())
    }

    #[allow(clippy::too_many_arguments)]
    async fn flush_current(
        &self,
        current_operations: &mut Vec<BulkOperation>,
        current_bytes: &mut usize,
        flushed_requests: &mut usize,
        join_set: &mut JoinSet<GroupOutcome>,
        state: &mut DrainState,
        result: &mut DrainResult,
        stopped: &mut bool,
    ) -> Result<()> {
        if current_operations.is_empty() {
            return Ok(());
        }
        let mut operations = std::mem::take(current_operations);
        let request_bytes = std::mem::take(current_bytes);
        if join_set.len() >= self.config.max_concurrent_bulk_requests {
            if let Some(joined) = join_set.join_next().await {
                let outcome = joined.map_err(|error| {
                    FtsSyncError::Http(format!("bulk request task failed: {error}"))
                })?;
                self.process_group_outcome(outcome, state, result, stopped)
                    .await?;
            }
        }
        let mut body = String::with_capacity(request_bytes);
        for operation in &mut operations {
            body.push_str(&operation.body);
            operation.body.clear();
            operation.body.shrink_to_fit();
        }
        let client = Arc::clone(&self.client);
        *flushed_requests += 1;
        join_set.spawn(async move {
            let started = Instant::now();
            let response = client.bulk(&body).await;
            GroupOutcome {
                operations,
                request_bytes,
                duration: started.elapsed(),
                response,
            }
        });
        Ok(())
    }

    async fn process_group_outcome(
        &self,
        outcome: GroupOutcome,
        state: &mut DrainState,
        result: &mut DrainResult,
        stopped: &mut bool,
    ) -> Result<()> {
        let GroupOutcome {
            operations,
            request_bytes,
            duration,
            response,
        } = outcome;
        let request_items = operations.len();
        let message_tombstone_items = operations
            .iter()
            .filter(|operation| operation.message_tombstone)
            .count();
        let message_tombstone_sample =
            (message_tombstone_items > 0).then_some(message_tombstone_items);
        let works_in_request: HashSet<String> = operations
            .iter()
            .map(|operation| operation.key.clone())
            .collect();
        let mut failed_in_request: HashSet<String> = HashSet::new();

        result.bulk_bytes += request_bytes;
        result.bulk_items += request_items;
        result.bulk_requests += 1;

        match response {
            Err(error) => {
                let message = error.to_string();
                for key in &works_in_request {
                    if state.unsettled.contains_key(key) {
                        state.settle_failure(key, message.clone(), false);
                        failed_in_request.insert(key.clone());
                    }
                }
                result.bulk_request_samples.push(BulkRequestSample {
                    bytes: request_bytes,
                    duration_ms: duration.as_millis() as u64,
                    entities: summarize_entities(
                        &operations,
                        BulkRequestResult::RequestError,
                        None,
                    ),
                    items: request_items,
                    message_tombstone_items: message_tombstone_sample,
                    result: BulkRequestResult::RequestError,
                });
                self.settle_failures(state, result, stopped).await?;
            }
            Ok(response) => {
                if response.items.len() != request_items {
                    let message = format!(
                        "Elasticsearch bulk returned {} items for {} operations",
                        response.items.len(),
                        request_items
                    );
                    for key in &works_in_request {
                        if state.unsettled.contains_key(key) {
                            state.settle_failure(key, message.clone(), false);
                            failed_in_request.insert(key.clone());
                        }
                    }
                    result.bulk_request_samples.push(BulkRequestSample {
                        bytes: request_bytes,
                        duration_ms: duration.as_millis() as u64,
                        entities: summarize_entities(
                            &operations,
                            BulkRequestResult::ResponseError,
                            None,
                        ),
                        items: request_items,
                        message_tombstone_items: message_tombstone_sample,
                        result: BulkRequestResult::ResponseError,
                    });
                    self.settle_failures(state, result, stopped).await?;
                } else {
                    for (operation, item) in operations.iter().zip(response.items.iter()) {
                        if !state.progress.contains_key(&operation.key) {
                            continue;
                        }
                        let outcome_item = &item.index;
                        if is_accepted_item(outcome_item) {
                            let finished = {
                                let progress = state
                                    .progress
                                    .get_mut(&operation.key)
                                    .expect("progress exists for unsettled work");
                                progress.accepted += 1;
                                progress.remaining -= 1;
                                progress.remaining == 0 && progress.accepted > 0
                            };
                            if finished {
                                state.settle_ack(&operation.key);
                            }
                        } else if is_retired_generation_item(outcome_item) {
                            let finished = {
                                let progress = state
                                    .progress
                                    .get_mut(&operation.key)
                                    .expect("progress exists for unsettled work");
                                progress.remaining -= 1;
                                progress.retired_failures.push(outcome_item.clone());
                                if progress.remaining == 0 {
                                    Some((progress.accepted, progress.retired_failures[0].clone()))
                                } else {
                                    None
                                }
                            };
                            if let Some((accepted, retired)) = finished {
                                if accepted > 0 {
                                    state.settle_ack(&operation.key);
                                } else {
                                    let message = describe_bulk_failure(&retired);
                                    let permanent = is_permanent_status(retired.status);
                                    state.settle_failure(&operation.key, message, permanent);
                                    failed_in_request.insert(operation.key.clone());
                                }
                            }
                        } else {
                            let message = describe_bulk_failure(outcome_item);
                            let permanent = is_permanent_status(outcome_item.status);
                            state.settle_failure(&operation.key, message, permanent);
                            failed_in_request.insert(operation.key.clone());
                        }
                    }

                    let bulk_result = if failed_in_request.is_empty() {
                        BulkRequestResult::Success
                    } else if failed_in_request.len() == works_in_request.len() {
                        BulkRequestResult::ItemError
                    } else {
                        BulkRequestResult::Mixed
                    };
                    result.bulk_request_samples.push(BulkRequestSample {
                        bytes: request_bytes,
                        duration_ms: duration.as_millis() as u64,
                        entities: summarize_entities(
                            &operations,
                            bulk_result,
                            Some(&failed_in_request),
                        ),
                        items: request_items,
                        message_tombstone_items: message_tombstone_sample,
                        result: bulk_result,
                    });
                    self.settle_acks(state, result).await?;
                    self.settle_failures(state, result, stopped).await?;
                }
            }
        }
        Ok(())
    }
}
