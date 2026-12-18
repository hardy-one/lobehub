use std::collections::BTreeSet;

use serde_json::{json, Map, Value};
use sha2::{Digest, Sha256};
use uuid::Uuid;

use crate::entity::Entity;

const MIXED_TEXT_ANALYZER: &str = "lobehub_icu_english";
const MEMORY_TEXT_ANALYZER: &str = "lobehub_cjk_bigram_english";
const ICU_ANALYZER: &str = "lobehub_icu";
const FILENAME_ANALYZER: &str = "lobehub_filename";

fn keyword() -> Value {
    json!({ "type": "keyword" })
}

fn date() -> Value {
    json!({ "type": "date" })
}

fn integer() -> Value {
    json!({ "type": "integer" })
}

fn boolean() -> Value {
    json!({ "type": "boolean" })
}

fn mixed_text() -> Value {
    json!({ "type": "text", "analyzer": MIXED_TEXT_ANALYZER })
}

fn memory_text() -> Value {
    json!({ "type": "text", "analyzer": MEMORY_TEXT_ANALYZER })
}

fn memory_text_with_raw() -> Value {
    json!({
        "type": "text",
        "analyzer": MEMORY_TEXT_ANALYZER,
        "fields": { "raw": { "type": "keyword", "ignore_above": 256 } }
    })
}

fn icu_text() -> Value {
    json!({
        "type": "text",
        "analyzer": ICU_ANALYZER,
        "fields": { "raw": { "type": "keyword", "ignore_above": 256 } }
    })
}

fn file_name_text() -> Value {
    json!({
        "type": "text",
        "analyzer": FILENAME_ANALYZER,
        "fields": {
            "raw": { "type": "keyword", "ignore_above": 256 },
            "words": { "type": "text", "analyzer": ICU_ANALYZER }
        }
    })
}

fn insert_common(properties: &mut Map<String, Value>) {
    properties.insert("fts_search_sync_deleted".to_string(), boolean());
    properties.insert("created_at".to_string(), date());
    properties.insert("updated_at".to_string(), date());
}

fn insert_ownership(properties: &mut Map<String, Value>) {
    properties.insert("user_id".to_string(), keyword());
    properties.insert("visibility".to_string(), keyword());
    properties.insert("workspace_id".to_string(), keyword());
}

fn properties_from(entries: Vec<(&str, Value)>, ownership: bool) -> Map<String, Value> {
    let mut properties = Map::new();
    if ownership {
        insert_ownership(&mut properties);
    }
    insert_common(&mut properties);
    for (name, value) in entries {
        properties.insert(name.to_string(), value);
    }
    properties
}

/// Shared index analysis settings, matching `analysis.ts` in the baseline mappings module.
pub fn analysis_settings() -> Value {
    json!({
        "analyzer": {
            "lobehub_cjk_bigram_english": {
                "filter": [
                    "english_possessive_stemmer",
                    "icu_folding",
                    "cjk_bigram",
                    "english_stop",
                    "english_stemmer"
                ],
                "tokenizer": "standard",
                "type": "custom"
            },
            "lobehub_filename": {
                "filter": ["icu_folding"],
                "tokenizer": "lobehub_filename",
                "type": "custom"
            },
            "lobehub_icu": {
                "filter": ["icu_folding"],
                "tokenizer": "icu_tokenizer",
                "type": "custom"
            },
            "lobehub_icu_english": {
                "filter": [
                    "english_possessive_stemmer",
                    "icu_folding",
                    "english_stop",
                    "english_stemmer"
                ],
                "tokenizer": "icu_tokenizer",
                "type": "custom"
            }
        },
        "filter": {
            "english_possessive_stemmer": {
                "language": "possessive_english",
                "type": "stemmer"
            },
            "english_stemmer": {
                "language": "english",
                "type": "stemmer"
            },
            "english_stop": {
                "stopwords": "_english_",
                "type": "stop"
            }
        },
        "tokenizer": {
            "lobehub_filename": {
                "tokenize_on_chars": ["whitespace", "-", "_", "/", "."],
                "type": "char_group"
            }
        }
    })
}

/// Declared top-level mapping properties for `entity`, ported from
/// `0000-initial-search-indexes/mapping.ts`.
pub fn mapping_properties(entity: Entity) -> Map<String, Value> {
    match entity {
        Entity::Agents => properties_from(
            vec![
                ("description", mixed_text()),
                ("id", keyword()),
                ("slug", icu_text()),
                ("system_role", mixed_text()),
                ("tags", icu_text()),
                ("title", mixed_text()),
                ("virtual", boolean()),
            ],
            true,
        ),
        Entity::ChatGroups => properties_from(
            vec![
                ("content", mixed_text()),
                ("description", mixed_text()),
                ("group_id", keyword()),
                ("id", keyword()),
                ("title", mixed_text()),
            ],
            true,
        ),
        Entity::Documents => properties_from(
            vec![
                ("content", mixed_text()),
                ("description", mixed_text()),
                ("file_id", keyword()),
                ("file_type", keyword()),
                ("id", keyword()),
                ("knowledge_base_id", keyword()),
                ("knowledge_base_ids", keyword()),
                ("parent_id", keyword()),
                ("slug", icu_text()),
                ("source_type", keyword()),
                ("title", mixed_text()),
                ("total_char_count", integer()),
            ],
            true,
        ),
        Entity::Files => properties_from(
            vec![
                ("file_type", keyword()),
                ("id", keyword()),
                ("knowledge_base_ids", keyword()),
                ("name", file_name_text()),
                ("size", integer()),
                ("source", keyword()),
            ],
            true,
        ),
        Entity::KnowledgeBases => properties_from(
            vec![
                ("description", mixed_text()),
                ("id", keyword()),
                ("is_public", boolean()),
                ("name", icu_text()),
                ("type", keyword()),
            ],
            true,
        ),
        Entity::MemoryActivities => properties_from(
            vec![
                ("captured_at", date()),
                ("ends_at", date()),
                ("feedback", memory_text()),
                ("id", keyword()),
                ("narrative", memory_text()),
                ("notes", memory_text()),
                ("parent_details", memory_text()),
                ("parent_memory_categories", keyword()),
                ("parent_summary", memory_text()),
                ("parent_tags", keyword()),
                ("parent_title", memory_text()),
                ("starts_at", date()),
                ("status", keyword()),
                ("tags", keyword()),
                ("type", keyword()),
                ("user_id", keyword()),
                ("user_memory_id", keyword()),
            ],
            false,
        ),
        Entity::MemoryContexts => properties_from(
            vec![
                ("captured_at", date()),
                ("current_status", memory_text_with_raw()),
                ("description", memory_text()),
                ("id", keyword()),
                ("parent_text", memory_text()),
                ("parent_memory_categories", keyword()),
                ("parent_tags", keyword()),
                ("tags", keyword()),
                ("title", memory_text()),
                ("type", keyword()),
                ("user_id", keyword()),
                ("user_memory_ids", keyword()),
            ],
            false,
        ),
        Entity::MemoryExperiences => properties_from(
            vec![
                ("action", memory_text()),
                ("captured_at", date()),
                ("id", keyword()),
                ("key_learning", memory_text()),
                ("parent_details", memory_text()),
                ("parent_memory_categories", keyword()),
                ("parent_summary", memory_text()),
                ("parent_tags", keyword()),
                ("parent_title", memory_text()),
                ("possible_outcome", memory_text()),
                ("reasoning", memory_text()),
                ("situation", memory_text()),
                ("tags", keyword()),
                ("type", keyword()),
                ("user_id", keyword()),
                ("user_memory_id", keyword()),
            ],
            false,
        ),
        Entity::MemoryIdentities => properties_from(
            vec![
                ("captured_at", date()),
                ("description", memory_text()),
                ("episodic_date", date()),
                ("id", keyword()),
                ("parent_details", memory_text()),
                ("parent_memory_categories", keyword()),
                ("parent_summary", memory_text()),
                ("parent_tags", keyword()),
                ("parent_title", memory_text()),
                ("relationship", keyword()),
                ("role", memory_text()),
                ("tags", keyword()),
                ("type", keyword()),
                ("user_id", keyword()),
                ("user_memory_id", keyword()),
            ],
            false,
        ),
        Entity::MemoryPreferences => properties_from(
            vec![
                ("captured_at", date()),
                ("conclusion_directives", memory_text()),
                ("id", keyword()),
                ("parent_details", memory_text()),
                ("parent_memory_categories", keyword()),
                ("parent_summary", memory_text()),
                ("parent_tags", keyword()),
                ("parent_title", memory_text()),
                ("suggestions", memory_text()),
                ("tags", keyword()),
                ("type", keyword()),
                ("user_id", keyword()),
                ("user_memory_id", keyword()),
            ],
            false,
        ),
        Entity::Messages => properties_from(
            vec![
                ("agent_id", keyword()),
                ("content", mixed_text()),
                ("group_id", keyword()),
                ("id", keyword()),
                ("role", keyword()),
                ("session_id", keyword()),
                ("summary", mixed_text()),
                ("thread_id", keyword()),
                ("topic_id", keyword()),
                ("user_id", keyword()),
                ("workspace_id", keyword()),
            ],
            false,
        ),
        Entity::PersonaDocuments => properties_from(
            vec![
                ("captured_at", date()),
                ("id", keyword()),
                ("persona", memory_text()),
                ("profile", keyword()),
                ("tagline", memory_text()),
                ("user_id", keyword()),
                ("version", integer()),
            ],
            false,
        ),
        Entity::Topics => properties_from(
            vec![
                ("agent_id", keyword()),
                ("content", mixed_text()),
                ("description", mixed_text()),
                ("group_id", keyword()),
                ("id", keyword()),
                ("session_id", keyword()),
                ("status", keyword()),
                ("title", mixed_text()),
                ("user_id", keyword()),
                ("workspace_id", keyword()),
            ],
            false,
        ),
        Entity::UserMemories => properties_from(
            vec![
                ("captured_at", date()),
                ("details", memory_text()),
                ("id", keyword()),
                ("memory_category", keyword()),
                ("memory_layer", keyword()),
                ("status", keyword()),
                ("summary", memory_text()),
                ("tags", keyword()),
                ("title", memory_text()),
                ("user_id", keyword()),
            ],
            false,
        ),
    }
}

/// Full declared definition, matching `FTS_SEARCH_INDEX_DEFINITIONS[entity]`.
pub fn index_definition(entity: Entity) -> Value {
    json!({
        "mappings": {
            "dynamic": "strict",
            "properties": Value::Object(mapping_properties(entity)),
        },
        "schemaVersion": entity.schema_version(),
    })
}

/// Deterministic JSON with sorted object keys, matching `stableStringify` in `fingerprint.ts`.
pub fn stable_stringify(value: &Value) -> String {
    match value {
        Value::Null | Value::Bool(_) | Value::Number(_) | Value::String(_) => {
            serde_json::to_string(value).unwrap_or_else(|_| "null".to_string())
        }
        Value::Array(items) => {
            let rendered: Vec<String> = items.iter().map(stable_stringify).collect();
            format!("[{}]", rendered.join(","))
        }
        Value::Object(map) => {
            let mut entries: Vec<(&String, &Value)> = map.iter().collect();
            entries.sort_by_key(|(key, _)| *key);
            let rendered: Vec<String> = entries
                .into_iter()
                .map(|(key, item)| {
                    format!(
                        "{}:{}",
                        serde_json::to_string(key).unwrap_or_else(|_| "\"\"".to_string()),
                        stable_stringify(item)
                    )
                })
                .collect();
            format!("{{{}}}", rendered.join(","))
        }
    }
}

/// SHA-256 over `{analysis, mappings}` with sorted keys, matching
/// `getFtsSearchIndexSchemaFingerprint`.
pub fn schema_fingerprint(entity: Entity) -> String {
    let payload = json!({
        "analysis": analysis_settings(),
        "mappings": {
            "dynamic": "strict",
            "properties": Value::Object(mapping_properties(entity)),
        },
    });
    let digest = Sha256::digest(stable_stringify(&payload).as_bytes());
    digest.iter().map(|byte| format!("{byte:02x}")).collect()
}

/// Application `_meta` stamped on a newly created generation.
pub fn build_index_meta(entity: Entity, reindex_run_id: Uuid) -> Value {
    json!({
        "reindex_run_id": reindex_run_id.to_string(),
        "schema_fingerprint": schema_fingerprint(entity),
        "schema_version": entity.schema_version(),
    })
}

/// Body for `PUT /<index>` creating a physical generation.
pub fn index_create_body(entity: Entity, reindex_run_id: Uuid) -> Value {
    json!({
        "mappings": {
            "dynamic": "strict",
            "properties": Value::Object(mapping_properties(entity)),
            "_meta": build_index_meta(entity, reindex_run_id),
        },
        "settings": { "analysis": analysis_settings() },
    })
}

/// Returns the declared top-level field names for `entity`.
pub fn declared_fields(entity: Entity) -> BTreeSet<String> {
    mapping_properties(entity).keys().cloned().collect()
}

/// Prunes a projected document to fields the current mapping declares.
pub fn prune_document(entity: Entity, source: &Value) -> Value {
    let fields = declared_fields(entity);
    let Value::Object(map) = source else {
        return source.clone();
    };
    let mut pruned = Map::new();
    for (field, value) in map {
        if fields.contains(field) {
            pruned.insert(field.clone(), value.clone());
        }
    }
    Value::Object(pruned)
}

/// Compatibility result for one live generation's mapped properties.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct ProjectionCompatibility {
    pub missing_fields: Vec<String>,
    pub incompatible_fields: Vec<IncompatibleField>,
}

impl ProjectionCompatibility {
    pub fn compatible(&self) -> bool {
        self.missing_fields.is_empty() && self.incompatible_fields.is_empty()
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct IncompatibleField {
    pub field: String,
    pub current_type: String,
    pub target_type: Option<String>,
}

fn is_string_mapping_type(value: Option<&str>) -> bool {
    matches!(value, Some("keyword") | Some("text"))
}

fn target_type_of(property: &Value) -> Option<&str> {
    property.get("type").and_then(Value::as_str)
}

/// Compares a target generation's mapped properties against the declared projection, matching
/// `findFtsSearchProjectionIncompatibilities` in `projectionCompatibility.ts`.
pub fn projection_compatibility(
    entity: Entity,
    target_properties: &Map<String, Value>,
) -> ProjectionCompatibility {
    let declared = mapping_properties(entity);
    let mut fields: Vec<&String> = target_properties.keys().collect();
    fields.sort();

    let mut result = ProjectionCompatibility::default();
    for field in fields {
        let target_type = target_type_of(&target_properties[field]);
        let Some(current_property) = declared.get(field) else {
            result.missing_fields.push(field.clone());
            continue;
        };
        let current_type = target_type_of(current_property);
        if current_type == target_type
            || (is_string_mapping_type(current_type) && is_string_mapping_type(target_type))
        {
            continue;
        }
        result.incompatible_fields.push(IncompatibleField {
            field: field.clone(),
            current_type: current_type.unwrap_or("unknown").to_string(),
            target_type: target_type.map(ToString::to_string),
        });
    }
    result
}

/// Schema metadata mismatch, matching `findFtsSearchIndexSchemaMismatch`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum SchemaMismatch {
    Version { actual: u32, expected: u32 },
    Fingerprint { actual: String, expected: String },
}

pub fn find_schema_mismatch(entity: Entity, meta: &Value) -> Option<SchemaMismatch> {
    let schema_version = meta.get("schema_version").and_then(Value::as_u64)? as u32;
    let expected_version = entity.schema_version();
    if schema_version != expected_version {
        return Some(SchemaMismatch::Version {
            actual: schema_version,
            expected: expected_version,
        });
    }
    if let Some(fingerprint) = meta.get("schema_fingerprint").and_then(Value::as_str) {
        let expected = schema_fingerprint(entity);
        if fingerprint != expected {
            return Some(SchemaMismatch::Fingerprint {
                actual: fingerprint.to_string(),
                expected,
            });
        }
    }
    None
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn fingerprints_are_stable_and_entity_specific() {
        let agents = schema_fingerprint(Entity::Agents);
        assert_eq!(agents.len(), 64);
        assert_eq!(agents, schema_fingerprint(Entity::Agents));
        assert_ne!(agents, schema_fingerprint(Entity::Topics));
    }

    #[test]
    fn index_body_stamps_run_id_and_schema_metadata() {
        let run_id = Uuid::parse_str("01234567-89ab-4def-8abc-0123456789ab").unwrap();
        let body = index_create_body(Entity::Messages, run_id);
        assert_eq!(body["mappings"]["dynamic"], "strict");
        assert_eq!(
            body["mappings"]["_meta"]["reindex_run_id"],
            run_id.to_string()
        );
        assert_eq!(body["mappings"]["_meta"]["schema_version"], 1);
        assert_eq!(
            body["mappings"]["_meta"]["schema_fingerprint"],
            schema_fingerprint(Entity::Messages)
        );
        assert!(body["settings"]["analysis"]["analyzer"].is_object());
    }

    #[test]
    fn pruning_keeps_only_declared_fields() {
        let source = json!({
            "id": "m1",
            "role": "assistant",
            "content": "hello",
            "metadata": {"secret": true},
            "fts_search_sync_deleted": false,
        });
        let pruned = prune_document(Entity::Messages, &source);
        assert_eq!(pruned["id"], "m1");
        assert_eq!(pruned["fts_search_sync_deleted"], false);
        assert!(pruned.get("metadata").is_none());
    }

    #[test]
    fn compatibility_flags_missing_and_incompatible_types() {
        let declared = mapping_properties(Entity::Agents);
        let compatible = projection_compatibility(Entity::Agents, &declared);
        assert!(compatible.compatible());

        let target = json!({
            "id": { "type": "text" },
            "title": { "type": "integer" },
            "legacy_field": { "type": "keyword" },
        });
        let Value::Object(target) = target else {
            unreachable!()
        };
        let result = projection_compatibility(Entity::Agents, &target);
        assert!(!result.compatible());
        assert_eq!(result.missing_fields, vec!["legacy_field".to_string()]);
        assert_eq!(
            result.incompatible_fields,
            vec![IncompatibleField {
                field: "title".to_string(),
                current_type: "text".to_string(),
                target_type: Some("integer".to_string()),
            }]
        );
    }

    #[test]
    fn schema_mismatch_reports_version_then_fingerprint() {
        let meta = build_index_meta(Entity::Topics, Uuid::nil());
        assert!(find_schema_mismatch(Entity::Topics, &meta).is_none());

        let mut wrong_version = meta.clone();
        wrong_version["schema_version"] = json!(2);
        assert_eq!(
            find_schema_mismatch(Entity::Topics, &wrong_version),
            Some(SchemaMismatch::Version {
                actual: 2,
                expected: 1
            })
        );

        let mut wrong_fingerprint = meta;
        wrong_fingerprint["schema_fingerprint"] = json!("deadbeef");
        assert!(matches!(
            find_schema_mismatch(Entity::Topics, &wrong_fingerprint),
            Some(SchemaMismatch::Fingerprint { .. })
        ));
    }
}
