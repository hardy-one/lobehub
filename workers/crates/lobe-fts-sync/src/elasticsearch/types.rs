use std::collections::HashMap;
use std::time::Duration;

use serde::{Deserialize, Serialize};
use uuid::Uuid;

use crate::entity::Entity;
use crate::error::FtsSyncError;

const MAX_ERROR_TYPE_LENGTH: usize = 128;

/// Elasticsearch endpoint configuration.
#[derive(Debug, Clone)]
pub struct ElasticsearchConfig {
    pub base_url: String,
    pub api_key: Option<String>,
    pub index_namespace: String,
    pub request_timeout: Duration,
    pub allow_insecure_http: bool,
}

/// One item outcome from an Elasticsearch bulk response.
#[derive(Debug, Clone, Deserialize, Serialize, PartialEq, Eq)]
pub struct BulkResponseItem {
    pub index: BulkItemOutcome,
}

#[derive(Debug, Clone, Deserialize, Serialize, PartialEq, Eq)]
pub struct BulkItemOutcome {
    pub status: u16,
    #[serde(default)]
    pub error: Option<BulkItemError>,
}

#[derive(Debug, Clone, Deserialize, Serialize, PartialEq, Eq)]
pub struct BulkItemError {
    #[serde(rename = "type", default)]
    pub error_type: Option<String>,
}

impl BulkItemError {
    pub fn error_type(&self) -> &str {
        self.error_type.as_deref().unwrap_or("unknown")
    }
}

#[derive(Debug, Clone, Deserialize, Serialize, PartialEq, Eq)]
pub struct BulkResponse {
    #[serde(default)]
    pub errors: Option<bool>,
    pub items: Vec<BulkResponseItem>,
}

/// Result of `get_index_fields`: mapped fields per index plus incompatibilities.
#[derive(Debug, Clone, Default)]
pub struct IndexFieldsResult {
    pub fields_by_index: HashMap<String, Vec<String>>,
    pub incompatibilities: Vec<ProjectionIncompatibility>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ProjectionIncompatibility {
    pub entity: Entity,
    pub index: String,
    pub message: String,
}

/// Validated identity of a write-target generation.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct SyncIndexIdentity {
    pub index_uuid: Option<String>,
    pub physical_index: String,
    pub reindex_run_id: Uuid,
    pub schema_fingerprint: Option<String>,
    pub schema_version: u32,
}

/// Outcome of ensuring an alias points at a physical generation.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum AliasOutcome {
    Created,
    Existing,
    KeptOtherGeneration,
}

/// One physical generation discovered under an entity alias.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct GenerationDescription {
    pub aliased: bool,
    pub index: String,
    pub is_write_index: bool,
    pub state: GenerationState,
    pub version: Option<u32>,
    pub reindex_run_id: Option<Uuid>,
    pub schema_version: Option<u32>,
    pub schema_fingerprint: Option<String>,
    pub superseded_by_reindex_run_id: Option<String>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum GenerationState {
    Open,
    Closed,
}

pub(super) type AliasTable = HashMap<String, AliasIndexEntry>;

#[derive(Debug, Clone, Deserialize)]
pub(super) struct AliasIndexEntry {
    pub(super) aliases: HashMap<String, AliasTarget>,
}

#[derive(Debug, Clone, Deserialize)]
pub(super) struct AliasTarget {
    #[serde(default)]
    pub(super) is_write_index: Option<bool>,
}

pub(super) fn is_loopback_hostname(hostname: &str) -> bool {
    hostname == "127.0.0.1"
        || hostname == "[::1]"
        || hostname == "::1"
        || hostname == "localhost"
        || hostname.ends_with(".localhost")
}

pub(super) fn encode_uri_component(value: &str) -> String {
    let mut encoded = String::with_capacity(value.len());
    for byte in value.bytes() {
        let character = byte as char;
        if character.is_ascii_alphanumeric()
            || matches!(
                character,
                '-' | '_' | '.' | '!' | '~' | '*' | '\'' | '(' | ')'
            )
        {
            encoded.push(character);
        } else {
            encoded.push_str(&format!("%{byte:02X}"));
        }
    }
    encoded
}

pub(super) fn join_encoded(values: impl IntoIterator<Item = String>) -> String {
    values
        .into_iter()
        .map(|value| encode_uri_component(&value))
        .collect::<Vec<_>>()
        .join(",")
}

pub(super) fn invalid_response(message: impl Into<String>) -> FtsSyncError {
    FtsSyncError::InvalidResponse(message.into())
}

/// True when an Elasticsearch item status is a permanent failure: 4xx except 408 and 429.
pub fn is_permanent_status(status: u16) -> bool {
    (400..500).contains(&status) && status != 408 && status != 429
}

/// Bounded error type identifier for a bulk item, truncating to 128 characters.
pub fn summarize_bulk_error(outcome: &BulkItemOutcome) -> (u16, String) {
    let error_type = outcome
        .error
        .as_ref()
        .map(BulkItemError::error_type)
        .unwrap_or("unknown");
    let truncated: String = error_type.chars().take(MAX_ERROR_TYPE_LENGTH).collect();
    (outcome.status, truncated)
}

/// Describes a bulk item failure using only status and bounded error type.
pub fn describe_bulk_failure(outcome: &BulkItemOutcome) -> String {
    let (status, error_type) = summarize_bulk_error(outcome);
    format!("Elasticsearch bulk item failed ({status}, type={error_type})")
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::elasticsearch::ElasticsearchClient;

    fn config(url: &str, api_key: Option<&str>, allow_insecure_http: bool) -> ElasticsearchConfig {
        ElasticsearchConfig {
            base_url: url.to_string(),
            api_key: api_key.map(ToString::to_string),
            index_namespace: "test".to_string(),
            request_timeout: Duration::from_secs(1),
            allow_insecure_http,
        }
    }

    #[test]
    fn transport_requires_https_outside_loopback_and_never_leaks_keys_over_plaintext() {
        assert!(
            ElasticsearchClient::new(config("http://es.example.com", Some("k"), false)).is_err()
        );
        assert!(ElasticsearchClient::new(config("https://es.example.com", None, false)).is_err());
        assert!(
            ElasticsearchClient::new(config("http://es.example.com", Some("k"), true)).is_err()
        );
        assert!(ElasticsearchClient::new(config("http://es.example.com", None, true)).is_ok());
        assert!(
            ElasticsearchClient::new(config("http://localhost:9200", Some("k"), false)).is_ok()
        );
        assert!(
            ElasticsearchClient::new(config("https://es.example.com", Some("k"), false)).is_ok()
        );
        assert!(ElasticsearchClient::new(config(
            &format!("https://user:{}@es.example.com", "secret"),
            Some("k"),
            false,
        ))
        .is_err());
    }

    #[test]
    fn permanent_status_classification_matches_baseline() {
        assert!(is_permanent_status(400));
        assert!(is_permanent_status(404));
        assert!(!is_permanent_status(408));
        assert!(!is_permanent_status(429));
        assert!(!is_permanent_status(500));
        // 409 is handled as an accepted external-version conflict before classification.
        assert!(is_permanent_status(409));
    }

    #[test]
    fn bulk_error_summary_truncates_type() {
        let long_type = "x".repeat(300);
        let outcome = BulkItemOutcome {
            status: 400,
            error: Some(BulkItemError {
                error_type: Some(long_type),
            }),
        };
        let (status, error_type) = summarize_bulk_error(&outcome);
        assert_eq!(status, 400);
        assert_eq!(error_type.len(), 128);
        assert_eq!(
            describe_bulk_failure(&outcome),
            format!("Elasticsearch bulk item failed (400, type={error_type})")
        );
    }

    #[test]
    fn uri_component_encoding_matches_javascript() {
        assert_eq!(
            encode_uri_component("lobehub-agents-v*"),
            "lobehub-agents-v*"
        );
        assert_eq!(encode_uri_component("a/b c"), "a%2Fb%20c");
        assert_eq!(
            join_encoded(["a", "b"].into_iter().map(ToString::to_string)),
            "a,b"
        );
    }
}
