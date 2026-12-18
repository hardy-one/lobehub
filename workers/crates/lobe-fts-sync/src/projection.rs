use async_trait::async_trait;
use serde_json::Value;
use sqlx::{PgPool, Row};

use crate::entity::Entity;
use crate::error::Result;

/// One projected search document ready for Elasticsearch.
#[derive(Debug, Clone, PartialEq)]
pub struct ProjectedDocument {
    pub id: String,
    pub source: Value,
}

/// Source of canonical PostgreSQL → search projection documents.
#[async_trait]
pub trait ProjectionSource: Send + Sync {
    /// Builds documents for the given ids. Unknown or filtered-out rows are simply omitted.
    async fn build_by_ids(&self, entity: Entity, ids: &[String]) -> Result<Vec<ProjectedDocument>>;

    /// Builds one bounded keyset page ordered by `id` (used by full reindex).
    async fn build_batch(
        &self,
        entity: Entity,
        after_id: Option<&str>,
        limit: usize,
    ) -> Result<Vec<ProjectedDocument>>;
}

/// PostgreSQL-backed projection source mirroring `FtsSearchDocumentBuilder`.
#[derive(Debug, Clone)]
pub struct PgProjectionSource {
    pool: PgPool,
}

impl PgProjectionSource {
    pub fn new(pool: PgPool) -> Self {
        Self { pool }
    }
}

fn select_clause(entity: Entity) -> &'static str {
    match entity {
        Entity::Agents => {
            r#"
            t.id::text AS id,
            jsonb_build_object(
              'id', t.id, 'user_id', t.user_id, 'workspace_id', t.workspace_id,
              'title', t.title, 'description', t.description, 'slug', t.slug,
              'tags', COALESCE(t.tags, '[]'::jsonb), 'system_role', t.system_role,
              'virtual', t.virtual, 'visibility', t.visibility,
              'created_at', t.created_at, 'updated_at', t.updated_at
            ) AS doc
        "#
        }
        Entity::Topics => {
            r#"
            t.id::text AS id,
            jsonb_build_object(
              'id', t.id, 'agent_id', t.agent_id, 'content', t.content,
              'created_at', t.created_at, 'description', t.description,
              'group_id', t.group_id, 'session_id', t.session_id, 'status', t.status,
              'title', t.title, 'updated_at', t.updated_at,
              'user_id', t.user_id, 'workspace_id', t.workspace_id
            ) AS doc
        "#
        }
        Entity::Files => {
            r#"
            t.id::text AS id,
            jsonb_build_object(
              'id', t.id, 'user_id', t.user_id, 'workspace_id', t.workspace_id,
              'file_type', t.file_type, 'name', t.name, 'size', t.size,
              'source', t.source, 'visibility', t.visibility,
              'created_at', t.created_at, 'updated_at', t.updated_at,
              'knowledge_base_ids', COALESCE((
                SELECT jsonb_agg(DISTINCT kbf.knowledge_base_id ORDER BY kbf.knowledge_base_id)
                FROM public.knowledge_base_files kbf
                WHERE kbf.file_id = t.id
              ), '[]'::jsonb)
            ) AS doc
        "#
        }
        Entity::KnowledgeBases => {
            r#"
            t.id::text AS id,
            jsonb_build_object(
              'id', t.id, 'name', t.name, 'description', t.description, 'type', t.type,
              'is_public', t.is_public, 'user_id', t.user_id, 'workspace_id', t.workspace_id,
              'visibility', t.visibility, 'created_at', t.created_at, 'updated_at', t.updated_at
            ) AS doc
        "#
        }
        Entity::UserMemories => {
            r#"
            t.id::text AS id,
            jsonb_build_object(
              'id', t.id, 'user_id', t.user_id, 'details', t.details,
              'memory_category', t.memory_category, 'memory_layer', t.memory_layer,
              'status', t.status, 'summary', t.summary, 'title', t.title,
              'tags', COALESCE(to_jsonb(t.tags), '[]'::jsonb),
              'captured_at', t.captured_at, 'created_at', t.created_at,
              'updated_at', t.updated_at
            ) AS doc
        "#
        }
        Entity::ChatGroups => {
            r#"
            t.id::text AS id,
            jsonb_build_object(
              'id', t.id, 'user_id', t.user_id, 'workspace_id', t.workspace_id,
              'title', t.title, 'description', t.description, 'group_id', t.group_id,
              'content', t.content, 'visibility', t.visibility,
              'created_at', t.created_at, 'updated_at', t.updated_at
            ) AS doc
        "#
        }
        Entity::MemoryContexts => {
            r#"
            t.id::text AS id,
            jsonb_build_object(
              'id', t.id, 'user_id', t.user_id, 'captured_at', t.captured_at,
              'created_at', t.created_at, 'updated_at', t.updated_at,
              'current_status', t.current_status, 'description', t.description,
              'title', t.title, 'type', t.type,
              'tags', COALESCE(to_jsonb(t.tags), '[]'::jsonb),
              'user_memory_ids', COALESCE(t.user_memory_ids, '[]'::jsonb),
              'parent_memory_categories', COALESCE((
                SELECT jsonb_agg(DISTINCT m.memory_category ORDER BY m.memory_category)
                FROM public.user_memories m
                WHERE m.user_id = t.user_id AND m.memory_category IS NOT NULL
                  AND m.id IN (
                    SELECT jsonb_array_elements_text(COALESCE(t.user_memory_ids, '[]'::jsonb))
                  )
              ), '[]'::jsonb),
              'parent_tags', COALESCE((
                SELECT jsonb_agg(DISTINCT x.tag ORDER BY x.tag)
                FROM public.user_memories m
                CROSS JOIN LATERAL jsonb_array_elements_text(
                  COALESCE(to_jsonb(m.tags), '[]'::jsonb)
                ) AS x(tag)
                WHERE m.user_id = t.user_id
                  AND m.id IN (
                    SELECT jsonb_array_elements_text(COALESCE(t.user_memory_ids, '[]'::jsonb))
                  )
              ), '[]'::jsonb),
              'parent_text', COALESCE((
                SELECT jsonb_agg(concat_ws(' ', m.title, m.summary, m.details))
                FROM public.user_memories m
                WHERE m.user_id = t.user_id
                  AND m.id IN (
                    SELECT jsonb_array_elements_text(COALESCE(t.user_memory_ids, '[]'::jsonb))
                  )
              ), '[]'::jsonb)
            ) AS doc
        "#
        }
        Entity::MemoryPreferences => {
            r#"
            t.id::text AS id,
            jsonb_build_object(
              'id', t.id, 'user_id', t.user_id, 'user_memory_id', t.user_memory_id,
              'captured_at', t.captured_at, 'created_at', t.created_at,
              'updated_at', t.updated_at, 'conclusion_directives', t.conclusion_directives,
              'suggestions', t.suggestions, 'type', t.type,
              'tags', COALESCE(to_jsonb(t.tags), '[]'::jsonb),
              'parent_title', m.title, 'parent_summary', m.summary,
              'parent_details', m.details,
              'parent_memory_categories', CASE
                WHEN m.memory_category IS NULL THEN '[]'::jsonb
                ELSE jsonb_build_array(m.memory_category)
              END,
              'parent_tags', COALESCE(to_jsonb(m.tags), '[]'::jsonb)
            ) AS doc
        "#
        }
        Entity::MemoryActivities => {
            r#"
            t.id::text AS id,
            jsonb_build_object(
              'id', t.id, 'user_id', t.user_id, 'user_memory_id', t.user_memory_id,
              'captured_at', t.captured_at, 'created_at', t.created_at,
              'updated_at', t.updated_at, 'starts_at', t.starts_at, 'ends_at', t.ends_at,
              'status', t.status, 'type', t.type, 'notes', t.notes, 'narrative', t.narrative,
              'feedback', t.feedback,
              'tags', COALESCE(to_jsonb(t.tags), '[]'::jsonb),
              'parent_title', m.title, 'parent_summary', m.summary,
              'parent_details', m.details,
              'parent_memory_categories', CASE
                WHEN m.memory_category IS NULL THEN '[]'::jsonb
                ELSE jsonb_build_array(m.memory_category)
              END,
              'parent_tags', COALESCE(to_jsonb(m.tags), '[]'::jsonb)
            ) AS doc
        "#
        }
        Entity::MemoryIdentities => {
            r#"
            t.id::text AS id,
            jsonb_build_object(
              'id', t.id, 'user_id', t.user_id, 'user_memory_id', t.user_memory_id,
              'captured_at', t.captured_at, 'created_at', t.created_at,
              'updated_at', t.updated_at, 'description', t.description, 'role', t.role,
              'relationship', t.relationship, 'episodic_date', t.episodic_date, 'type', t.type,
              'tags', COALESCE(to_jsonb(t.tags), '[]'::jsonb),
              'parent_title', m.title, 'parent_summary', m.summary,
              'parent_details', m.details,
              'parent_memory_categories', CASE
                WHEN m.memory_category IS NULL THEN '[]'::jsonb
                ELSE jsonb_build_array(m.memory_category)
              END,
              'parent_tags', COALESCE(to_jsonb(m.tags), '[]'::jsonb)
            ) AS doc
        "#
        }
        Entity::MemoryExperiences => {
            r#"
            t.id::text AS id,
            jsonb_build_object(
              'id', t.id, 'user_id', t.user_id, 'user_memory_id', t.user_memory_id,
              'captured_at', t.captured_at, 'created_at', t.created_at,
              'updated_at', t.updated_at, 'situation', t.situation, 'reasoning', t.reasoning,
              'possible_outcome', t.possible_outcome, 'action', t.action,
              'key_learning', t.key_learning, 'type', t.type,
              'tags', COALESCE(to_jsonb(t.tags), '[]'::jsonb),
              'parent_title', m.title, 'parent_summary', m.summary,
              'parent_details', m.details,
              'parent_memory_categories', CASE
                WHEN m.memory_category IS NULL THEN '[]'::jsonb
                ELSE jsonb_build_array(m.memory_category)
              END,
              'parent_tags', COALESCE(to_jsonb(m.tags), '[]'::jsonb)
            ) AS doc
        "#
        }
        Entity::PersonaDocuments => {
            r#"
            t.id::text AS id,
            jsonb_build_object(
              'id', t.id, 'user_id', t.user_id, 'persona', t.persona, 'profile', t.profile,
              'tagline', t.tagline, 'version', t.version,
              'captured_at', t.captured_at, 'created_at', t.created_at,
              'updated_at', t.updated_at
            ) AS doc
        "#
        }
        Entity::Documents => {
            r#"
            t.id::text AS id,
            jsonb_build_object(
              'id', t.id, 'user_id', t.user_id, 'workspace_id', t.workspace_id,
              'title', t.title, 'description', t.description,
              'content', left(t.content, 1000000),
              'file_id', t.file_id, 'file_type', t.file_type,
              'knowledge_base_id', t.knowledge_base_id, 'parent_id', t.parent_id,
              'slug', t.slug, 'source_type', t.source_type,
              'total_char_count', t.total_char_count, 'visibility', t.visibility,
              'created_at', t.created_at, 'updated_at', t.updated_at,
              'knowledge_base_ids', COALESCE((
                SELECT jsonb_agg(DISTINCT kb ORDER BY kb)
                FROM unnest(
                  ARRAY[t.knowledge_base_id] || ARRAY(
                    SELECT kbf.knowledge_base_id
                    FROM public.knowledge_base_files kbf
                    WHERE t.file_id IS NOT NULL AND kbf.file_id = t.file_id
                  )
                ) AS u(kb)
                WHERE kb IS NOT NULL
              ), '[]'::jsonb)
            ) AS doc
        "#
        }
        Entity::Messages => {
            r#"
            t.id::text AS id,
            jsonb_build_object(
              'id', t.id, 'user_id', t.user_id, 'workspace_id', t.workspace_id,
              'agent_id', t.agent_id, 'group_id', t.group_id, 'session_id', t.session_id,
              'thread_id', t.thread_id, 'topic_id', t.topic_id, 'role', t.role,
              'content', t.content, 'summary', t.summary,
              'created_at', t.created_at, 'updated_at', t.updated_at
            ) AS doc
        "#
        }
    }
}

fn from_clause(entity: Entity) -> &'static str {
    match entity {
        Entity::Agents => "public.agents t",
        Entity::Topics => "public.topics t",
        Entity::Files => "public.files t",
        Entity::KnowledgeBases => "public.knowledge_bases t",
        Entity::UserMemories => "public.user_memories t",
        Entity::ChatGroups => "public.chat_groups t",
        Entity::MemoryContexts => "public.user_memories_contexts t",
        Entity::MemoryPreferences => {
            "public.user_memories_preferences t LEFT JOIN public.user_memories m ON m.id = t.user_memory_id AND m.user_id = t.user_id"
        },
        Entity::MemoryActivities => {
            "public.user_memories_activities t LEFT JOIN public.user_memories m ON m.id = t.user_memory_id AND m.user_id = t.user_id"
        },
        Entity::MemoryIdentities => {
            "public.user_memories_identities t LEFT JOIN public.user_memories m ON m.id = t.user_memory_id AND m.user_id = t.user_id"
        },
        Entity::MemoryExperiences => {
            "public.user_memories_experiences t LEFT JOIN public.user_memories m ON m.id = t.user_memory_id AND m.user_id = t.user_id"
        },
        Entity::PersonaDocuments => "public.user_memory_persona_documents t",
        Entity::Documents => "public.documents t",
        Entity::Messages => "public.messages t",
    }
}

fn extra_where(entity: Entity) -> &'static str {
    match entity {
        Entity::Files => "AND NOT COALESCE(t.metadata ? 'agentShare', false)",
        Entity::Documents => {
            r#"
            AND NOT COALESCE(t.metadata ? 'agentShare', false)
            AND (
              t.file_id IS NULL OR NOT EXISTS (
                SELECT 1 FROM public.files f
                WHERE f.id = t.file_id AND COALESCE(f.metadata ? 'agentShare', false)
              )
            )
            "#
        }
        Entity::Messages => {
            r#"
            AND t.role <> 'tool'
            AND (
              COALESCE(t.content ~ U&'[^[:space:]\00A0\1680\2000-\200A\2028\2029\202F\205F\FEFF]', false)
              OR COALESCE(t.summary ~ U&'[^[:space:]\00A0\1680\2000-\200A\2028\2029\202F\205F\FEFF]', false)
            )
            "#
        }
        _ => "",
    }
}

fn row_to_document(row: &sqlx::postgres::PgRow) -> Result<ProjectedDocument> {
    Ok(ProjectedDocument {
        id: row.try_get("id")?,
        source: row.try_get("doc")?,
    })
}

#[async_trait]
impl ProjectionSource for PgProjectionSource {
    async fn build_by_ids(&self, entity: Entity, ids: &[String]) -> Result<Vec<ProjectedDocument>> {
        let mut normalized: Vec<String> = ids.iter().filter(|id| !id.is_empty()).cloned().collect();
        normalized.sort();
        normalized.dedup();
        if normalized.is_empty() {
            return Ok(Vec::new());
        }

        let sql = format!(
            "SELECT {} FROM {} WHERE t.id::text = ANY($1::text[]) {}",
            select_clause(entity),
            from_clause(entity),
            extra_where(entity)
        );
        let rows = sqlx::query(&sql)
            .bind(normalized)
            .fetch_all(&self.pool)
            .await?;
        rows.iter().map(row_to_document).collect()
    }

    async fn build_batch(
        &self,
        entity: Entity,
        after_id: Option<&str>,
        limit: usize,
    ) -> Result<Vec<ProjectedDocument>> {
        if limit == 0 {
            return Ok(Vec::new());
        }
        let sql = format!(
            "SELECT {} FROM {} WHERE ($1::text IS NULL OR t.id::text > $1) {} ORDER BY t.id LIMIT $2::bigint",
            select_clause(entity),
            from_clause(entity),
            extra_where(entity)
        );
        let rows = sqlx::query(&sql)
            .bind(after_id.map(ToString::to_string))
            .bind(limit as i64)
            .fetch_all(&self.pool)
            .await?;
        rows.iter().map(row_to_document).collect()
    }
}
