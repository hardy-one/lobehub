use std::fmt;
use std::str::FromStr;

use serde::{Deserialize, Serialize};
use uuid::Uuid;

use crate::error::{FtsSyncError, Result};

/// Ordered search document entities, matching `FTS_SEARCH_DOCUMENT_ENTITIES` in
/// `packages/types/src/ftsSearch.ts`.
pub const FTS_SEARCH_DOCUMENT_ENTITIES: [Entity; 14] = [
    Entity::Agents,
    Entity::Topics,
    Entity::Files,
    Entity::KnowledgeBases,
    Entity::UserMemories,
    Entity::ChatGroups,
    Entity::MemoryContexts,
    Entity::MemoryPreferences,
    Entity::MemoryActivities,
    Entity::MemoryIdentities,
    Entity::MemoryExperiences,
    Entity::PersonaDocuments,
    Entity::Documents,
    Entity::Messages,
];

/// One full-text search projection entity.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize)]
pub enum Entity {
    Agents,
    Topics,
    Files,
    KnowledgeBases,
    UserMemories,
    ChatGroups,
    MemoryContexts,
    MemoryPreferences,
    MemoryActivities,
    MemoryIdentities,
    MemoryExperiences,
    PersonaDocuments,
    Documents,
    Messages,
}

impl Entity {
    pub const ALL: [Entity; 14] = FTS_SEARCH_DOCUMENT_ENTITIES;

    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Agents => "agents",
            Self::Topics => "topics",
            Self::Files => "files",
            Self::KnowledgeBases => "knowledgeBases",
            Self::UserMemories => "userMemories",
            Self::ChatGroups => "chatGroups",
            Self::MemoryContexts => "memoryContexts",
            Self::MemoryPreferences => "memoryPreferences",
            Self::MemoryActivities => "memoryActivities",
            Self::MemoryIdentities => "memoryIdentities",
            Self::MemoryExperiences => "memoryExperiences",
            Self::PersonaDocuments => "personaDocuments",
            Self::Documents => "documents",
            Self::Messages => "messages",
        }
    }

    /// Alias segment produced by `toIndexSegment`: uppercase letters become `-<lowercase>`.
    pub const fn alias_segment(self) -> &'static str {
        match self {
            Self::Agents => "agents",
            Self::Topics => "topics",
            Self::Files => "files",
            Self::KnowledgeBases => "knowledge-bases",
            Self::UserMemories => "user-memories",
            Self::ChatGroups => "chat-groups",
            Self::MemoryContexts => "memory-contexts",
            Self::MemoryPreferences => "memory-preferences",
            Self::MemoryActivities => "memory-activities",
            Self::MemoryIdentities => "memory-identities",
            Self::MemoryExperiences => "memory-experiences",
            Self::PersonaDocuments => "persona-documents",
            Self::Documents => "documents",
            Self::Messages => "messages",
        }
    }

    /// Deployment-prefixed alias name, e.g. `lobehub-agents`.
    pub fn alias(self, namespace: &str) -> String {
        format!("{namespace}-{}", self.alias_segment())
    }

    /// Physical generation index name, e.g. `lobehub-agents-v1` or
    /// `lobehub-agents-v1-r<run-id>`.
    pub fn physical_index_name(
        self,
        namespace: &str,
        version: u32,
        run_id: Option<Uuid>,
    ) -> String {
        let alias = self.alias(namespace);
        match run_id {
            Some(run_id) => format!("{alias}-v{version}-r{run_id}"),
            None => format!("{alias}-v{version}"),
        }
    }

    /// Current declared schema generation. All current baseline definitions are v1.
    pub const fn schema_version(self) -> u32 {
        1
    }

    /// Tables whose writers are fenced while reserving a reindex revision, matching
    /// `getFtsSearchSyncCaptureSourceTables` in `captureInfrastructure.ts`.
    pub const fn source_tables(self) -> &'static [&'static str] {
        match self {
            Self::Agents => &["agents"],
            Self::Topics => &["topics"],
            Self::Files => &["files", "knowledge_base_files"],
            Self::Documents => &["documents", "knowledge_base_files"],
            Self::KnowledgeBases => &["knowledge_bases"],
            Self::UserMemories => &["user_memories"],
            Self::ChatGroups => &["chat_groups"],
            Self::MemoryContexts => &["user_memories", "user_memories_contexts"],
            Self::MemoryPreferences => &["user_memories", "user_memories_preferences"],
            Self::MemoryActivities => &["user_memories", "user_memories_activities"],
            Self::MemoryIdentities => &["user_memories", "user_memories_identities"],
            Self::MemoryExperiences => &["user_memories", "user_memories_experiences"],
            Self::PersonaDocuments => &["user_memory_persona_documents"],
            Self::Messages => &["messages"],
        }
    }
}

impl fmt::Display for Entity {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(self.as_str())
    }
}

impl FromStr for Entity {
    type Err = FtsSyncError;

    fn from_str(value: &str) -> Result<Self> {
        Entity::ALL
            .into_iter()
            .find(|entity| entity.as_str() == value)
            .ok_or_else(|| FtsSyncError::InvalidArgument(format!("unknown search entity: {value}")))
    }
}

/// Parsed identity of a physical generation name (`<alias>-v<n>[-r<uuid>]`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct PhysicalIndexIdentity {
    pub built_schema_version: u32,
    pub reindex_run_id: Option<Uuid>,
}

fn is_hex_ascii(value: &str) -> bool {
    value.bytes().all(|byte| byte.is_ascii_hexdigit())
}

fn parse_reindex_run_id(value: &str) -> Option<Uuid> {
    let bytes = value.as_bytes();
    if bytes.len() != 36 {
        return None;
    }
    let groups = [8usize, 4, 4, 4, 12];
    let mut offset = 0;
    for (group_index, length) in groups.into_iter().enumerate() {
        let group = value.get(offset..offset + length)?;
        if !is_hex_ascii(group) {
            return None;
        }
        if group_index == 2 {
            let version = group.as_bytes().first().copied()?;
            if !(b'1'..=b'8').contains(&version) {
                return None;
            }
        }
        if group_index == 3 {
            let variant = group.as_bytes().first().copied()?.to_ascii_lowercase();
            if !matches!(variant, b'8' | b'9' | b'a' | b'b') {
                return None;
            }
        }
        offset += length;
        if group_index < groups.len() - 1 {
            if bytes.get(offset) != Some(&b'-') {
                return None;
            }
            offset += 1;
        }
    }
    Uuid::parse_str(value).ok()
}

/// Parses the canonical `<alias>-v<n>` and same-schema rebuild `<alias>-v<n>-r<uuid>` names.
///
/// Mirrors `parseFtsSearchPhysicalIndexName` in
/// `packages/database/src/repositories/ftsSearchDocument/mappings.ts`.
pub fn parse_physical_index_name(alias: &str, index: &str) -> Option<PhysicalIndexIdentity> {
    let prefix = format!("{alias}-v");
    let suffix = index.strip_prefix(&prefix)?;
    let (version_text, run_id_text) = match suffix.split_once("-r") {
        Some((version, run_id)) => (version, Some(run_id)),
        None => (suffix, None),
    };
    if version_text.is_empty() || !version_text.bytes().all(|byte| byte.is_ascii_digit()) {
        return None;
    }
    let built_schema_version: u32 = version_text.parse().ok()?;
    if built_schema_version < 1 {
        return None;
    }
    let reindex_run_id = match run_id_text {
        Some(value) => Some(parse_reindex_run_id(value)?),
        None => None,
    };
    Some(PhysicalIndexIdentity {
        built_schema_version,
        reindex_run_id,
    })
}

/// Returns the union of capture source tables for `entities`, preserving first-seen order.
pub fn capture_source_tables(entities: &[Entity]) -> Vec<&'static str> {
    let mut tables = Vec::new();
    for entity in entities {
        for table in entity.source_tables() {
            if !tables.contains(table) {
                tables.push(*table);
            }
        }
    }
    tables
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn aliases_and_physical_names_match_baseline() {
        assert_eq!(Entity::ChatGroups.alias("lobehub"), "lobehub-chat-groups");
        assert_eq!(
            Entity::PersonaDocuments.physical_index_name("lobehub", 1, None),
            "lobehub-persona-documents-v1"
        );
        let run_id = Uuid::parse_str("01234567-89ab-4def-8abc-0123456789ab").unwrap();
        assert_eq!(
            Entity::Agents.physical_index_name("lobehub", 2, Some(run_id)),
            "lobehub-agents-v2-r01234567-89ab-4def-8abc-0123456789ab"
        );
    }

    #[test]
    fn parses_physical_generation_names_strictly() {
        let alias = "lobehub-agents";
        let plain = parse_physical_index_name(alias, "lobehub-agents-v1").unwrap();
        assert_eq!(plain.built_schema_version, 1);
        assert!(plain.reindex_run_id.is_none());

        let rebuild = parse_physical_index_name(
            alias,
            "lobehub-agents-v3-r01234567-89AB-4def-8abc-0123456789ab",
        )
        .unwrap();
        assert_eq!(rebuild.built_schema_version, 3);
        assert!(rebuild.reindex_run_id.is_some());

        assert!(parse_physical_index_name(alias, "lobehub-agents-v0").is_none());
        assert!(parse_physical_index_name(alias, "lobehub-agents-vx").is_none());
        assert!(parse_physical_index_name(alias, "lobehub-agents-v1-rnot-a-uuid").is_none());
        assert!(parse_physical_index_name("other", "lobehub-agents-v1").is_none());
        // Version nibble must be 1-8 and variant nibble 8/9/a/b.
        assert!(parse_physical_index_name(
            alias,
            "lobehub-agents-v1-r01234567-89ab-9def-8abc-0123456789ab"
        )
        .is_none());
        assert!(parse_physical_index_name(
            alias,
            "lobehub-agents-v1-r01234567-89ab-4def-cabc-0123456789ab"
        )
        .is_none());
    }

    #[test]
    fn captures_source_tables_for_fanout_entities() {
        let tables = capture_source_tables(&[Entity::Files, Entity::MemoryContexts]);
        assert_eq!(
            tables,
            vec![
                "files",
                "knowledge_base_files",
                "user_memories",
                "user_memories_contexts"
            ]
        );
    }
}
