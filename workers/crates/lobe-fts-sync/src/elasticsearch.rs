mod types;

use std::collections::HashMap;
use std::time::Duration;

use reqwest::Url;
use serde_json::{json, Map, Value};
use uuid::Uuid;

use crate::entity::{parse_physical_index_name, Entity};
use crate::error::{FtsSyncError, Result};
use crate::mappings::{find_schema_mismatch, projection_compatibility, SchemaMismatch};

pub use types::{
    describe_bulk_failure, is_permanent_status, summarize_bulk_error, AliasOutcome, BulkItemError,
    BulkItemOutcome, BulkResponse, BulkResponseItem, ElasticsearchConfig, GenerationDescription,
    GenerationState, IndexFieldsResult, ProjectionIncompatibility, SyncIndexIdentity,
};
use types::{
    encode_uri_component, invalid_response, is_loopback_hostname, join_encoded, AliasTable,
};

/// HTTP client for Elasticsearch sync and reindex operations.
#[derive(Debug)]
pub struct ElasticsearchClient {
    base_url: String,
    authorization_header: Option<String>,
    http: reqwest::Client,
    index_namespace: String,
    request_timeout: Duration,
}

impl ElasticsearchClient {
    /// Builds a client after enforcing the baseline transport security boundary:
    /// HTTPS unless loopback or explicit insecure opt-in, no embedded credentials, and an API key
    /// is required unless insecure HTTP is enabled. An API key is never sent over plaintext HTTP to
    /// a non-loopback host.
    pub fn new(config: ElasticsearchConfig) -> Result<Self> {
        let url = Url::parse(&config.base_url).map_err(|_| {
            FtsSyncError::Config("Elasticsearch URL must be a valid absolute URL".to_string())
        })?;
        let authority = url
            .as_str()
            .split_once("://")
            .map(|(_, rest)| rest.split('/').next().unwrap_or(""))
            .unwrap_or("");
        if !url.username().is_empty() || authority.contains('@') {
            return Err(FtsSyncError::Config(
                "Elasticsearch URL must not contain embedded credentials".to_string(),
            ));
        }
        if url.scheme() != "https" && url.scheme() != "http" {
            return Err(FtsSyncError::Config(
                "Elasticsearch URL must use HTTPS unless it targets loopback".to_string(),
            ));
        }
        let hostname = url
            .host_str()
            .ok_or_else(|| {
                FtsSyncError::Config("Elasticsearch URL must include a host".to_string())
            })?
            .trim_matches(|c| c == '[' || c == ']')
            .to_string();
        let is_plaintext = url.scheme() == "http";
        let allowed_plaintext =
            is_plaintext && (is_loopback_hostname(&hostname) || config.allow_insecure_http);
        if !allowed_plaintext && url.scheme() != "https" {
            return Err(FtsSyncError::Config(
                "Elasticsearch URL must use HTTPS unless it targets loopback".to_string(),
            ));
        }
        if config.index_namespace.trim().is_empty() {
            return Err(FtsSyncError::Config(
                "Elasticsearch index namespace is required".to_string(),
            ));
        }

        let authorization_header = match config.api_key.as_deref() {
            Some(api_key) if !api_key.is_empty() => {
                if is_plaintext && !is_loopback_hostname(&hostname) {
                    return Err(FtsSyncError::Config(
                        "Elasticsearch API key must not be sent over plaintext HTTP; use HTTPS or remove ES_API_KEY"
                            .to_string(),
                    ));
                }
                Some(format!("ApiKey {api_key}"))
            }
            _ => {
                if !config.allow_insecure_http {
                    return Err(FtsSyncError::Config(
                        "Elasticsearch API key is required unless ES_ALLOW_INSECURE_HTTP=true"
                            .to_string(),
                    ));
                }
                None
            }
        };

        let http = reqwest::Client::builder()
            .timeout(config.request_timeout)
            .build()
            .map_err(|error| FtsSyncError::Http(format!("build HTTP client: {error}")))?;

        Ok(Self {
            base_url: config.base_url.trim_end_matches('/').to_string(),
            authorization_header,
            http,
            index_namespace: config.index_namespace,
            request_timeout: config.request_timeout,
        })
    }

    pub fn index_namespace(&self) -> &str {
        &self.index_namespace
    }

    fn endpoint(&self, path: &str) -> String {
        format!("{}{}", self.base_url, path)
    }

    fn with_auth(&self, builder: reqwest::RequestBuilder) -> reqwest::RequestBuilder {
        match &self.authorization_header {
            Some(header) => builder.header(reqwest::header::AUTHORIZATION, header),
            None => builder,
        }
    }

    async fn read_json(&self, response: reqwest::Response, context: &str) -> Result<Value> {
        let bytes = response
            .bytes()
            .await
            .map_err(|error| FtsSyncError::Http(format!("{context}: {error}")))?;
        serde_json::from_slice(&bytes)
            .map_err(|error| invalid_response(format!("{context} is not valid JSON: {error}")))
    }

    async fn get_value(&self, path: &str, context: &str) -> Result<(u16, Value)> {
        let response = self
            .with_auth(self.http.get(self.endpoint(path)))
            .timeout(self.request_timeout)
            .send()
            .await
            .map_err(|error| FtsSyncError::Http(format!("{context}: {error}")))?;
        let status = response.status().as_u16();
        let value = self.read_json(response, context).await?;
        Ok((status, value))
    }

    /// Executes one Elasticsearch bulk request with NDJSON actions.
    pub async fn bulk(&self, body: &str) -> Result<BulkResponse> {
        let response = self
            .with_auth(
                self.http
                    .post(self.endpoint("/_bulk"))
                    .header(reqwest::header::CONTENT_TYPE, "application/x-ndjson")
                    .body(body.to_string()),
            )
            .timeout(self.request_timeout)
            .send()
            .await
            .map_err(|error| FtsSyncError::Http(format!("Elasticsearch bulk request: {error}")))?;
        if !response.status().is_success() {
            return Err(FtsSyncError::Http(format!(
                "Elasticsearch bulk request failed ({})",
                response.status().as_u16()
            )));
        }
        let value = self
            .read_json(response, "Elasticsearch bulk response")
            .await?;
        serde_json::from_value::<BulkResponse>(value).map_err(|error| {
            invalid_response(format!(
                "Elasticsearch bulk response has an invalid shape: {error}"
            ))
        })
    }

    async fn fetch_alias_table(&self, path: &str) -> Result<AliasTable> {
        let (status, value) = self.get_value(path, "Elasticsearch alias lookup").await?;
        if !(200..300).contains(&status) {
            return Err(FtsSyncError::Http(format!(
                "Elasticsearch full-text search sync alias check failed ({status})"
            )));
        }
        let table: AliasTable = serde_json::from_value(value).map_err(|error| {
            invalid_response(format!(
                "Elasticsearch alias response has an invalid shape: {error}"
            ))
        })?;
        Ok(table)
    }

    fn select_write_target(table: &AliasTable, alias: &str) -> Result<String> {
        let mut targets: Vec<(&String, Option<bool>)> = table
            .iter()
            .filter_map(|(index, entry)| {
                entry
                    .aliases
                    .get(alias)
                    .map(|target| (index, target.is_write_index))
            })
            .collect();
        targets.sort_by_key(|(index, _)| *index);
        let explicit: Vec<&str> = targets
            .iter()
            .filter(|(_, is_write_index)| *is_write_index == Some(true))
            .map(|(index, _)| index.as_str())
            .collect();
        if explicit.len() == 1 {
            return Ok(explicit[0].to_string());
        }
        if targets.len() == 1 && targets[0].1 != Some(false) {
            return Ok(targets[0].0.clone());
        }
        Err(FtsSyncError::InvalidResponse(format!(
            "Elasticsearch full-text search sync destination is not a writable alias: {alias}"
        )))
    }

    async fn get_write_target_map(&self, aliases: &[String]) -> Result<HashMap<String, String>> {
        let alias_table = self
            .fetch_alias_table(&format!(
                "/_alias/{}",
                join_encoded(aliases.iter().cloned())
            ))
            .await?;
        let mut targets = HashMap::new();
        for alias in aliases {
            targets.insert(
                alias.clone(),
                Self::select_write_target(&alias_table, alias)?,
            );
        }
        Ok(targets)
    }

    /// Resolves every live open physical generation for each alias.
    ///
    /// A generation matches `<alias>-v<n>` or `<alias>-v<n>-r<run-id>`; the alias's writable index
    /// is always included even if named differently. Only open indexes are returned: a retiring
    /// generation is closed first, which drops it from the target list.
    pub async fn get_generation_targets(
        &self,
        aliases: &[String],
    ) -> Result<HashMap<String, Vec<String>>> {
        if aliases.is_empty() {
            return Ok(HashMap::new());
        }
        let alias_path = join_encoded(aliases.iter().cloned());
        let pattern_path = join_encoded(aliases.iter().map(|alias| format!("{alias}-v*")));
        let alias_path = format!("/_alias/{alias_path}");
        let generation_path =
            format!("/{pattern_path}/_alias?expand_wildcards=open&allow_no_indices=true");
        let (alias_table, generation_table) = tokio::try_join!(
            self.fetch_alias_table(&alias_path),
            self.fetch_alias_table(&generation_path)
        )?;

        let mut sorted_aliases = aliases.to_vec();
        sorted_aliases.sort();
        let mut targets = HashMap::new();
        for alias in sorted_aliases {
            let write_index = Self::select_write_target(&alias_table, &alias)?;
            let mut generations: Vec<String> = generation_table
                .keys()
                .filter(|index| parse_physical_index_name(&alias, index).is_some())
                .cloned()
                .collect();
            if !generations.contains(&write_index) {
                generations.push(write_index);
            }
            generations.sort();
            targets.insert(alias, generations);
        }
        Ok(targets)
    }

    /// Validates mapped fields for each physical index and returns the field names per index.
    pub async fn get_index_fields(
        &self,
        entities_by_index: &HashMap<String, Entity>,
    ) -> Result<IndexFieldsResult> {
        if entities_by_index.is_empty() {
            return Ok(IndexFieldsResult::default());
        }
        let mut indexes: Vec<String> = entities_by_index.keys().cloned().collect();
        indexes.sort();
        let path = format!(
            "/{}/_mapping?filter_path=*.mappings._meta,*.mappings.properties",
            join_encoded(indexes.iter().cloned())
        );
        let (status, value) = self
            .get_value(&path, "Elasticsearch full-text search sync field lookup")
            .await?;
        if !(200..300).contains(&status) {
            return Err(FtsSyncError::Http(format!(
                "Elasticsearch full-text search sync field lookup failed ({status})"
            )));
        }
        let response = value.as_object().ok_or_else(|| {
            invalid_response("Elasticsearch full-text search sync field lookup is not an object")
        })?;

        let mut fields_by_index = HashMap::new();
        let mut incompatibilities = Vec::new();
        for index in &indexes {
            let entry = response
                .get(index)
                .and_then(Value::as_object)
                .ok_or_else(|| {
                    invalid_response(format!(
                        "Elasticsearch full-text search sync field lookup is missing index {index}"
                    ))
                })?;
            let mappings = entry
                .get("mappings")
                .and_then(Value::as_object)
                .ok_or_else(|| {
                    invalid_response(format!(
                        "Elasticsearch full-text search sync field lookup has invalid mappings for index {index}"
                    ))
                })?;
            let properties = match mappings.get("properties") {
                None | Some(Value::Null) => Map::new(),
                Some(Value::Object(properties)) => properties.clone(),
                Some(_) => {
                    return Err(invalid_response(format!(
                        "Elasticsearch full-text search sync field lookup has invalid properties for index {index}"
                    )))
                },
            };
            for (field, property) in &properties {
                if !property.is_object() {
                    return Err(invalid_response(format!(
                        "Elasticsearch mapping property {field} is not an object on index {index}"
                    )));
                }
                if let Some(mapping_type) = property.get("type") {
                    if !mapping_type.is_string() {
                        return Err(invalid_response(format!(
                            "Elasticsearch mapping property {field} has a non-string type on index {index}"
                        )));
                    }
                }
            }
            let entity = entities_by_index[index];
            let parsed_meta = if let Some(meta) = mappings.get("_meta") {
                let meta = meta.as_object().ok_or_else(|| {
                    invalid_response(format!(
                        "Elasticsearch mapping metadata is not an object on index {index}"
                    ))
                })?;
                let run_id = meta
                    .get("reindex_run_id")
                    .and_then(Value::as_str)
                    .and_then(|value| Uuid::parse_str(value).ok())
                    .ok_or_else(|| {
                        invalid_response(format!(
                            "Elasticsearch mapping metadata has an invalid reindex_run_id on index {index}"
                        ))
                    })?;
                let schema_version = meta
                    .get("schema_version")
                    .and_then(Value::as_u64)
                    .filter(|value| *value > 0)
                    .ok_or_else(|| {
                        invalid_response(format!(
                            "Elasticsearch mapping metadata has an invalid schema_version on index {index}"
                        ))
                    })?;
                Some((run_id, schema_version as u32))
            } else {
                None
            };
            let alias = entity.alias(&self.index_namespace);
            if let Some(identity) = parse_physical_index_name(&alias, index) {
                if let Some(identity_run_id) = identity.reindex_run_id {
                    let compatible = parsed_meta.is_some_and(|(run_id, schema_version)| {
                        identity_run_id == run_id && schema_version >= identity.built_schema_version
                    });
                    if !compatible {
                        return Err(invalid_response(format!(
                            "Elasticsearch full-text search rebuild generation {index} has incompatible reindex metadata"
                        )));
                    }
                }
            }

            let compatibility = projection_compatibility(entity, &properties);
            if !compatibility.compatible() {
                let details = [
                    compatibility
                        .missing_fields
                        .iter()
                        .map(|field| {
                            format!("target field {field} is missing from the current mapping")
                        })
                        .collect::<Vec<_>>(),
                    compatibility
                        .incompatible_fields
                        .iter()
                        .map(|field| {
                            format!(
                                "target field {} uses {} but the current mapping uses {}",
                                field.field,
                                field.target_type.as_deref().unwrap_or("an unknown type"),
                                field.current_type
                            )
                        })
                        .collect::<Vec<_>>(),
                ]
                .concat()
                .join("; ");
                incompatibilities.push(ProjectionIncompatibility {
                    entity,
                    index: index.clone(),
                    message: format!(
                        "Elasticsearch full-text search index {index} is incompatible with the current {entity} projection: {details}. Retire the index before syncing {entity}."
                    ),
                });
            }
            let mut fields: Vec<String> = properties.keys().cloned().collect();
            fields.sort();
            fields_by_index.insert(index.clone(), fields);
        }
        Ok(IndexFieldsResult {
            fields_by_index,
            incompatibilities,
        })
    }

    /// Fails closed unless every destination alias is writable, maps a boolean tombstone field,
    /// and does not implement a newer schema generation than the deployed code.
    pub async fn assert_sync_aliases(
        &self,
        entities: &[Entity],
    ) -> Result<HashMap<String, SyncIndexIdentity>> {
        let mut aliases = Vec::with_capacity(entities.len());
        let mut entity_by_alias = HashMap::new();
        for entity in entities {
            let alias = entity.alias(&self.index_namespace);
            aliases.push(alias.clone());
            entity_by_alias.insert(alias, *entity);
        }
        if aliases.is_empty() {
            return Ok(HashMap::new());
        }
        let write_targets = self.get_write_target_map(&aliases).await?;
        let mut physical_indexes: Vec<String> = write_targets.values().cloned().collect();
        physical_indexes.sort();
        physical_indexes.dedup();
        let path = format!(
            "/{}?filter_path=*.mappings,*.settings.index.analysis,*.settings.index.uuid",
            join_encoded(physical_indexes.iter().cloned())
        );
        let (status, value) = self
            .get_value(
                &path,
                "Elasticsearch full-text search sync index identity check",
            )
            .await?;
        if !(200..300).contains(&status) {
            return Err(FtsSyncError::Http(format!(
                "Elasticsearch full-text search sync index identity check failed ({status})"
            )));
        }
        let response = value.as_object().ok_or_else(|| {
            invalid_response("Elasticsearch index identity response is not an object")
        })?;

        let mut identities = HashMap::new();
        let mut ordered_aliases: Vec<&String> = write_targets.keys().collect();
        ordered_aliases.sort();
        for alias in ordered_aliases {
            let physical_index = &write_targets[alias];
            let entity = entity_by_alias[alias];
            let entry = response
                .get(physical_index)
                .and_then(Value::as_object)
                .ok_or_else(|| {
                    invalid_response(format!(
                        "Elasticsearch full-text search sync index identity is missing for alias: {alias}"
                    ))
                })?;
            let mappings = entry
                .get("mappings")
                .and_then(Value::as_object)
                .ok_or_else(|| {
                    invalid_response(format!(
                        "Elasticsearch full-text search sync index identity has invalid mappings for {physical_index}"
                    ))
                })?;
            let properties = mappings
                .get("properties")
                .and_then(Value::as_object)
                .cloned()
                .unwrap_or_default();
            let tombstone_ok = properties
                .get("fts_search_sync_deleted")
                .and_then(|value| value.get("type"))
                .and_then(Value::as_str)
                == Some("boolean");
            if !tombstone_ok {
                return Err(invalid_response(format!(
                    "Elasticsearch full-text search sync alias lacks a boolean fts_search_sync_deleted mapping: {alias}"
                )));
            }
            let meta = mappings
                .get("_meta")
                .and_then(Value::as_object)
                .ok_or_else(|| {
                    invalid_response(format!(
                        "Elasticsearch full-text search sync index identity is missing _meta for alias: {alias}"
                    ))
                })?;
            let reindex_run_id = meta
                .get("reindex_run_id")
                .and_then(Value::as_str)
                .and_then(|value| Uuid::parse_str(value).ok())
                .ok_or_else(|| {
                    invalid_response(format!(
                        "Elasticsearch full-text search sync alias has an invalid reindex_run_id: {alias}"
                    ))
                })?;
            let schema_version = meta
                .get("schema_version")
                .and_then(Value::as_u64)
                .filter(|value| *value > 0)
                .ok_or_else(|| {
                    invalid_response(format!(
                        "Elasticsearch full-text search sync alias has an invalid schema_version: {alias}"
                    ))
                })? as u32;
            let schema_fingerprint = meta
                .get("schema_fingerprint")
                .and_then(Value::as_str)
                .map(ToString::to_string);
            if let Some(mismatch) = find_schema_mismatch(
                entity,
                &json!({
                    "schema_version": schema_version,
                    "schema_fingerprint": schema_fingerprint,
                }),
            ) {
                match mismatch {
                    SchemaMismatch::Version { actual, expected } if actual > expected => {
                        return Err(invalid_response(format!(
                            "Elasticsearch full-text search alias {alias} implements schema version {actual} but the deployed code declares v{expected}; promote the v{expected} generation or deploy matching code"
                        )));
                    }
                    SchemaMismatch::Version { .. } => {
                        // An older live generation is the normal state during a rolling rebuild.
                    }
                    SchemaMismatch::Fingerprint { .. } => {
                        return Err(invalid_response(format!(
                            "Elasticsearch full-text search alias {alias} was built from a different v{schema_version} mapping than the deployed code declares; rebuild the index generation"
                        )));
                    }
                }
            }
            let settings = entry
                .get("settings")
                .and_then(Value::as_object)
                .and_then(|settings| settings.get("index"))
                .and_then(Value::as_object)
                .ok_or_else(|| {
                    invalid_response(format!(
                        "Elasticsearch full-text search sync index identity is missing settings for alias: {alias}"
                    ))
                })?;
            if !settings
                .get("analysis")
                .map(Value::is_object)
                .unwrap_or(false)
            {
                return Err(invalid_response(format!(
                    "Elasticsearch full-text search sync index identity is missing analysis settings for alias: {alias}"
                )));
            }
            let index_uuid = match settings.get("uuid") {
                None | Some(Value::Null) => None,
                Some(Value::String(uuid)) if !uuid.trim().is_empty() => Some(uuid.clone()),
                Some(_) => {
                    return Err(invalid_response(format!(
                        "Elasticsearch full-text search sync index identity has an invalid uuid for alias: {alias}"
                    )))
                },
            };
            identities.insert(
                alias.clone(),
                SyncIndexIdentity {
                    index_uuid,
                    physical_index: physical_index.clone(),
                    reindex_run_id,
                    schema_fingerprint,
                    schema_version,
                },
            );
        }
        Ok(identities)
    }

    async fn send_json(
        &self,
        method: reqwest::Method,
        path: &str,
        body: Option<Value>,
        context: &str,
    ) -> Result<(u16, Value)> {
        let mut builder = self
            .with_auth(self.http.request(method, self.endpoint(path)))
            .timeout(self.request_timeout);
        if let Some(body) = body {
            builder = builder.json(&body);
        }
        let response = builder
            .send()
            .await
            .map_err(|error| FtsSyncError::Http(format!("{context}: {error}")))?;
        let status = response.status().as_u16();
        let value = self.read_json(response, context).await?;
        Ok((status, value))
    }

    fn assert_acknowledged(status: u16, value: &Value, operation: &str) -> Result<()> {
        if !(200..300).contains(&status) {
            return Err(FtsSyncError::Http(format!(
                "Elasticsearch {operation} failed ({status})"
            )));
        }
        if value.get("acknowledged").and_then(Value::as_bool) != Some(true) {
            return Err(invalid_response(format!(
                "Elasticsearch did not acknowledge {operation}"
            )));
        }
        Ok(())
    }

    /// Creates a physical generation index or verifies an existing one matches the body.
    pub async fn ensure_index(
        &self,
        index: &str,
        body: &Value,
        create_if_missing: bool,
    ) -> Result<()> {
        let encoded = encode_uri_component(index);
        let head = self
            .with_auth(self.http.head(self.endpoint(&format!("/{encoded}"))))
            .timeout(self.request_timeout)
            .send()
            .await
            .map_err(|error| FtsSyncError::Http(format!("Elasticsearch index check: {error}")))?;
        if head.status().is_success() {
            let (status, mapping) = self
                .get_value(
                    &format!("/{encoded}/_mapping"),
                    "Elasticsearch mapping check",
                )
                .await?;
            if !(200..300).contains(&status) {
                return Err(FtsSyncError::Http(format!(
                    "Elasticsearch mapping check failed for {index} ({status})"
                )));
            }
            let actual = mapping
                .get(index)
                .and_then(|entry| entry.get("mappings"))
                .and_then(Value::as_object)
                .ok_or_else(|| {
                    invalid_response(format!(
                        "Elasticsearch mapping response has an invalid shape for {index}"
                    ))
                })?;
            let expected = body
                .get("mappings")
                .and_then(Value::as_object)
                .ok_or_else(|| invalid_response("index body is missing mappings"))?;
            if actual.get("dynamic") != expected.get("dynamic") {
                return Err(invalid_response(format!(
                    "Elasticsearch index mapping or reindex run identity is incompatible for {index}"
                )));
            }
            let actual_meta = actual.get("_meta").and_then(Value::as_object);
            let expected_meta = expected.get("_meta").and_then(Value::as_object);
            let meta_matches = match (actual_meta, expected_meta) {
                (Some(actual_meta), Some(expected_meta)) => {
                    actual_meta.get("reindex_run_id") == expected_meta.get("reindex_run_id")
                        && actual_meta.get("schema_version") == expected_meta.get("schema_version")
                }
                _ => false,
            };
            if !meta_matches {
                return Err(invalid_response(format!(
                    "Elasticsearch index mapping or reindex run identity is incompatible for {index}; restore the matching checkpoint or use a clean target"
                )));
            }
            if let (Some(actual_fingerprint), Some(expected_fingerprint)) = (
                actual_meta.and_then(|meta| meta.get("schema_fingerprint")),
                expected_meta.and_then(|meta| meta.get("schema_fingerprint")),
            ) {
                if actual_fingerprint != expected_fingerprint {
                    return Err(invalid_response(format!(
                        "Elasticsearch index {index} was built from a different mapping than the code declares; bump the schema version and rebuild instead of resuming"
                    )));
                }
            }
            let (settings_status, settings) = self
                .get_value(
                    &format!(
                        "/{encoded}/_settings?flat_settings=false&filter_path=*.settings.index.analysis"
                    ),
                    "Elasticsearch analysis settings check",
                )
                .await?;
            if !(200..300).contains(&settings_status) {
                return Err(FtsSyncError::Http(format!(
                    "Elasticsearch analysis settings check failed for {index} ({settings_status})"
                )));
            }
            let actual_analysis = settings
                .get(index)
                .and_then(|entry| entry.get("settings"))
                .and_then(|entry| entry.get("index"))
                .and_then(|entry| entry.get("analysis"));
            let expected_analysis = body
                .get("settings")
                .and_then(|settings| settings.get("analysis"));
            if actual_analysis != expected_analysis {
                return Err(invalid_response(format!(
                    "Elasticsearch analysis settings are incompatible for {index}"
                )));
            }
            return Ok(());
        }
        if head.status().as_u16() != 404 {
            return Err(FtsSyncError::Http(format!(
                "Elasticsearch index check failed for {index} ({})",
                head.status().as_u16()
            )));
        }
        if !create_if_missing {
            return Err(FtsSyncError::Reindex(format!(
                "Elasticsearch index {index} is missing; use a clean target for a full backfill"
            )));
        }
        let (status, value) = self
            .send_json(
                reqwest::Method::PUT,
                &format!("/{encoded}"),
                Some(body.clone()),
                "Elasticsearch index creation",
            )
            .await?;
        Self::assert_acknowledged(status, &value, &format!("index creation for {index}"))
    }

    /// Ensures an alias exists; when it already points at another managed generation, leaves it
    /// alone so an explicit promote step moves traffic after the backfill completes.
    pub async fn ensure_alias(&self, alias: &str, physical_index: &str) -> Result<AliasOutcome> {
        let encoded = encode_uri_component(alias);
        let response = self
            .with_auth(self.http.get(self.endpoint(&format!("/_alias/{encoded}"))))
            .timeout(self.request_timeout)
            .send()
            .await
            .map_err(|error| FtsSyncError::Http(format!("Elasticsearch alias check: {error}")))?;
        let status = response.status().as_u16();
        if (200..300).contains(&status) {
            let value = self
                .read_json(response, "Elasticsearch alias response")
                .await?;
            let table: AliasTable = serde_json::from_value(value).map_err(|error| {
                invalid_response(format!(
                    "Elasticsearch alias response has an invalid shape for {alias}: {error}"
                ))
            })?;
            let targets: Vec<(&String, Option<bool>)> = table
                .iter()
                .filter_map(|(index, entry)| {
                    entry
                        .aliases
                        .get(alias)
                        .map(|target| (index, target.is_write_index))
                })
                .collect();
            if targets.len() == 1 && targets[0].0 == physical_index && targets[0].1 != Some(false) {
                return Ok(AliasOutcome::Existing);
            }
            if targets.len() == 1
                && parse_physical_index_name(alias, targets[0].0).is_some()
                && targets[0].1 != Some(false)
            {
                return Ok(AliasOutcome::KeptOtherGeneration);
            }
            let target_names = targets
                .iter()
                .map(|(index, _)| index.as_str())
                .collect::<Vec<_>>()
                .join(", ");
            return Err(FtsSyncError::Reindex(format!(
                "Elasticsearch alias {alias} points to {} instead of a single writable {alias}-v<n>[-r<run-id>] generation",
                if target_names.is_empty() {
                    "no index".to_string()
                } else {
                    target_names
                }
            )));
        }
        if status != 404 {
            return Err(FtsSyncError::Http(format!(
                "Elasticsearch alias check failed for {alias} ({status})"
            )));
        }
        let (create_status, value) = self
            .send_json(
                reqwest::Method::POST,
                "/_aliases",
                Some(json!({
                    "actions": [{ "add": { "alias": alias, "index": physical_index, "is_write_index": true } }]
                })),
                "Elasticsearch alias creation",
            )
            .await?;
        Self::assert_acknowledged(
            create_status,
            &value,
            &format!("alias creation for {alias}"),
        )?;
        Ok(AliasOutcome::Created)
    }

    /// Lists every physical generation of `alias`, open or closed, with metadata and state.
    pub async fn describe_generations(&self, alias: &str) -> Result<Vec<GenerationDescription>> {
        let pattern_encoded = encode_uri_component(&format!("{alias}-v*"));
        let alias_encoded = encode_uri_component(alias);
        let cat_path = format!(
            "/_cat/indices/{pattern_encoded}?format=json&h=index,status&expand_wildcards=all&allow_no_indices=true"
        );
        let (cat_status, cat_value) = self
            .get_value(&cat_path, "Elasticsearch generation listing")
            .await?;
        if !(200..300).contains(&cat_status) {
            return Err(FtsSyncError::Http(format!(
                "Elasticsearch generation listing failed for {alias} ({cat_status})"
            )));
        }
        let cat_entries = cat_value.as_array().ok_or_else(|| {
            invalid_response(format!(
                "Elasticsearch generation listing has an invalid shape for {alias}"
            ))
        })?;
        let mut states: HashMap<String, GenerationState> = HashMap::new();
        for entry in cat_entries {
            let index = entry.get("index").and_then(Value::as_str).ok_or_else(|| {
                invalid_response(format!(
                    "Elasticsearch generation listing has an invalid shape for {alias}"
                ))
            })?;
            if parse_physical_index_name(alias, index).is_none() {
                continue;
            }
            let status = entry.get("status").and_then(Value::as_str).ok_or_else(|| {
                invalid_response(format!(
                    "Elasticsearch generation listing has an invalid shape for {alias}"
                ))
            })?;
            let state = if status == "close" {
                GenerationState::Closed
            } else {
                GenerationState::Open
            };
            states.insert(index.to_string(), state);
        }

        let alias_response = self
            .with_auth(
                self.http
                    .get(self.endpoint(&format!("/_alias/{alias_encoded}"))),
            )
            .timeout(self.request_timeout)
            .send()
            .await
            .map_err(|error| FtsSyncError::Http(format!("Elasticsearch alias check: {error}")))?;
        let alias_status = alias_response.status().as_u16();
        let mut alias_targets: HashMap<String, Option<bool>> = HashMap::new();
        if (200..300).contains(&alias_status) {
            let value = self
                .read_json(alias_response, "Elasticsearch alias response")
                .await?;
            let table: AliasTable = serde_json::from_value(value).map_err(|error| {
                invalid_response(format!(
                    "Elasticsearch alias response has an invalid shape for {alias}: {error}"
                ))
            })?;
            for (index, entry) in table {
                if let Some(target) = entry.aliases.get(alias) {
                    alias_targets.insert(index, target.is_write_index);
                }
            }
        } else if alias_status != 404 {
            return Err(FtsSyncError::Http(format!(
                "Elasticsearch alias check failed for {alias} ({alias_status})"
            )));
        }
        for index in alias_targets.keys() {
            states.entry(index.clone()).or_insert(GenerationState::Open);
        }

        let mut indexes: Vec<String> = states.keys().cloned().collect();
        indexes.sort();
        let mut details: HashMap<String, Value> = HashMap::new();
        if !indexes.is_empty() {
            let path = format!(
                "/{}?expand_wildcards=all&filter_path=*.mappings,*.settings.index.analysis",
                join_encoded(indexes.iter().cloned())
            );
            let (status, value) = self
                .get_value(&path, "Elasticsearch generation inspection")
                .await?;
            if !(200..300).contains(&status) {
                return Err(FtsSyncError::Http(format!(
                    "Elasticsearch generation inspection failed for {alias} ({status})"
                )));
            }
            let object = value.as_object().ok_or_else(|| {
                invalid_response(format!(
                    "Elasticsearch generation inspection has an invalid shape for {alias}"
                ))
            })?;
            for (index, detail) in object {
                details.insert(index.clone(), detail.clone());
            }
        }

        let mut generations = Vec::with_capacity(states.len());
        for (index, state) in states {
            let detail = details.get(&index);
            let meta = detail
                .and_then(|detail| detail.get("mappings"))
                .and_then(|mappings| mappings.get("_meta"))
                .and_then(Value::as_object);
            let reindex_run_id = meta
                .and_then(|meta| meta.get("reindex_run_id"))
                .and_then(Value::as_str)
                .and_then(|value| Uuid::parse_str(value).ok());
            let schema_version = meta
                .and_then(|meta| meta.get("schema_version"))
                .and_then(Value::as_u64)
                .map(|value| value as u32);
            let schema_fingerprint = meta
                .and_then(|meta| meta.get("schema_fingerprint"))
                .and_then(Value::as_str)
                .map(ToString::to_string);
            let superseded_by_reindex_run_id = meta
                .and_then(|meta| meta.get("superseded_by_reindex_run_id"))
                .and_then(Value::as_str)
                .map(ToString::to_string);
            let name_version = parse_physical_index_name(alias, &index)
                .map(|identity| identity.built_schema_version);
            let version = schema_version.or(name_version);
            let aliased = alias_targets.contains_key(&index);
            let is_write_index = aliased && alias_targets[&index] != Some(false);
            generations.push(GenerationDescription {
                aliased,
                index,
                is_write_index,
                state,
                version,
                reindex_run_id,
                schema_version,
                schema_fingerprint,
                superseded_by_reindex_run_id,
            });
        }
        generations.sort_by(|left, right| {
            left.version
                .unwrap_or(0)
                .cmp(&right.version.unwrap_or(0))
                .then_with(|| left.index.cmp(&right.index))
        });
        Ok(generations)
    }

    /// Atomically repoints `alias` at `to` and removes it from every other index in `from`.
    pub async fn promote_alias(&self, alias: &str, from: &[String], to: &str) -> Result<()> {
        let mut actions = Vec::new();
        for index in from {
            if index != to {
                actions.push(json!({ "remove": { "alias": alias, "index": index } }));
            }
        }
        actions.push(json!({ "add": { "alias": alias, "index": to, "is_write_index": true } }));
        let (status, value) = self
            .send_json(
                reqwest::Method::POST,
                "/_aliases",
                Some(json!({ "actions": actions })),
                "Elasticsearch alias promotion",
            )
            .await?;
        Self::assert_acknowledged(status, &value, &format!("alias promotion for {alias}"))
    }

    /// Stamps `_meta.superseded_by_reindex_run_id` on a detached previous generation.
    pub async fn mark_generation_superseded(
        &self,
        index: &str,
        superseded_by_reindex_run_id: &str,
    ) -> Result<()> {
        let encoded = encode_uri_component(index);
        let (status, value) = self
            .get_value(
                &format!("/{encoded}/_mapping?filter_path=*.mappings._meta"),
                "Elasticsearch generation metadata lookup",
            )
            .await?;
        if !(200..300).contains(&status) {
            return Err(FtsSyncError::Http(format!(
                "Elasticsearch generation metadata lookup failed for {index} ({status})"
            )));
        }
        let meta = value
            .get(index)
            .and_then(|entry| entry.get("mappings"))
            .and_then(|mappings| mappings.get("_meta"))
            .and_then(Value::as_object)
            .ok_or_else(|| {
                invalid_response(format!(
                    "Elasticsearch generation metadata response has an invalid shape for {index}"
                ))
            })?;
        if meta
            .get("superseded_by_reindex_run_id")
            .and_then(Value::as_str)
            == Some(superseded_by_reindex_run_id)
        {
            return Ok(());
        }
        let mut updated = meta.clone();
        updated.insert(
            "superseded_by_reindex_run_id".to_string(),
            Value::String(superseded_by_reindex_run_id.to_string()),
        );
        let (put_status, put_value) = self
            .send_json(
                reqwest::Method::PUT,
                &format!("/{encoded}/_mapping"),
                Some(json!({ "_meta": Value::Object(updated) })),
                "Elasticsearch generation supersession",
            )
            .await?;
        Self::assert_acknowledged(
            put_status,
            &put_value,
            &format!("generation supersession for {index}"),
        )
    }

    /// Closes an open retired generation so incremental sync stops targeting it.
    pub async fn close_index(&self, index: &str) -> Result<()> {
        let encoded = encode_uri_component(index);
        let (status, value) = self
            .send_json(
                reqwest::Method::POST,
                &format!("/{encoded}/_close"),
                None,
                "Elasticsearch index close",
            )
            .await?;
        Self::assert_acknowledged(status, &value, &format!("index close for {index}"))
    }

    /// Refreshes an index so counts and searches observe recent bulk writes.
    pub async fn refresh(&self, index: &str) -> Result<()> {
        let encoded = encode_uri_component(index);
        let response = self
            .with_auth(
                self.http
                    .post(self.endpoint(&format!("/{encoded}/_refresh")))
                    .body(String::new()),
            )
            .timeout(self.request_timeout)
            .send()
            .await
            .map_err(|error| FtsSyncError::Http(format!("Elasticsearch refresh: {error}")))?;
        if !response.status().is_success() {
            return Err(FtsSyncError::Http(format!(
                "Elasticsearch refresh failed ({})",
                response.status().as_u16()
            )));
        }
        Ok(())
    }

    /// Reads the document count of an index.
    pub async fn count(&self, index: &str) -> Result<u64> {
        let encoded = encode_uri_component(index);
        let (status, value) = self
            .get_value(&format!("/{encoded}/_count"), "Elasticsearch count request")
            .await?;
        if !(200..300).contains(&status) {
            return Err(FtsSyncError::Http(format!(
                "Elasticsearch count request failed for {index} ({status})"
            )));
        }
        value.get("count").and_then(Value::as_u64).ok_or_else(|| {
            invalid_response(format!(
                "Elasticsearch count response has an invalid shape for {index}"
            ))
        })
    }
}
