mod common;

use common::TestDatabase;
use lobe_fts_sync::{Entity, PgProjectionSource, ProjectionSource};
use serde_json::Value;

fn ids(values: &[&str]) -> Vec<String> {
    values.iter().map(|value| (*value).to_string()).collect()
}

async fn seed_source_rows(db: &TestDatabase) {
    let statements = [
        r#"INSERT INTO agents (id, user_id, title, description, slug, tags, system_role, virtual, visibility, workspace_id)
           VALUES ('agent-1', 'user-1', 'Agent Title', 'Agent Description', 'agent-slug', '["tag-a","tag-b"]'::jsonb, 'system role', true, 'public', 'ws-1')"#,
        r#"INSERT INTO topics (id, user_id, title, content, description, status, agent_id, session_id, group_id, workspace_id)
           VALUES ('topic-1', 'user-1', 'Topic Title', 'Topic Content', 'Topic Description', 'active', 'agent-1', 'session-1', 'group-1', 'ws-1')"#,
        r#"INSERT INTO files (id, user_id, file_type, name, size, url, source, visibility, workspace_id, metadata)
           VALUES ('file-1', 'user-1', 'application/pdf', 'report.pdf', 1234, 'https://example.com/report.pdf', 'upload', 'public', 'ws-1', '{}'::jsonb)"#,
        r#"INSERT INTO files (id, user_id, file_type, name, size, url, source, visibility, workspace_id, metadata)
           VALUES ('file-shared', 'user-1', 'text/plain', 'shared.txt', 10, 'https://example.com/shared.txt', 'upload', 'public', 'ws-1', '{"agentShare":{"shareId":"share-1"}}'::jsonb)"#,
        r#"INSERT INTO knowledge_bases (id, name, description, type, user_id, is_public, visibility, workspace_id)
           VALUES ('kb-1', 'Knowledge One', 'First KB', 'library', 'user-1', false, 'public', 'ws-1')"#,
        r#"INSERT INTO knowledge_bases (id, name, description, type, user_id, is_public, visibility, workspace_id)
           VALUES ('kb-2', 'Knowledge Two', 'Second KB', 'library', 'user-1', true, 'public', 'ws-1')"#,
        r#"INSERT INTO knowledge_base_files (knowledge_base_id, file_id, user_id) VALUES ('kb-1', 'file-1', 'user-1')"#,
        r#"INSERT INTO knowledge_base_files (knowledge_base_id, file_id, user_id) VALUES ('kb-2', 'file-1', 'user-1')"#,
        r#"INSERT INTO user_memories (id, user_id, memory_category, memory_layer, status, title, summary, details, tags, last_accessed_at)
           VALUES ('mem-1', 'user-1', 'concept', 'long_term', 'active', 'Mem Title', 'Mem Summary', 'Mem Details', ARRAY['m1','m2'], now())"#,
        r#"INSERT INTO user_memories_contexts (id, user_id, user_memory_ids, title, description, current_status, type, tags)
           VALUES ('ctx-1', 'user-1', '["mem-1"]'::jsonb, 'Context Title', 'Context Description', 'open', 'topic', ARRAY['c1'])"#,
        r#"INSERT INTO user_memories_preferences (id, user_id, user_memory_id, conclusion_directives, suggestions, type, tags)
           VALUES ('pref-1', 'user-1', 'mem-1', 'prefer direct answers', 'be concise', 'style', ARRAY['p1'])"#,
        r#"INSERT INTO user_memories_activities (id, user_id, user_memory_id, type, status, notes, narrative, feedback, tags, starts_at, ends_at)
           VALUES ('act-1', 'user-1', 'mem-1', 'task', 'done', 'Activity Notes', 'Activity Narrative', 'Activity Feedback', ARRAY['a1'], now() - interval '1 hour', now())"#,
        r#"INSERT INTO user_memories_identities (id, user_id, user_memory_id, description, role, relationship, type, tags, episodic_date)
           VALUES ('ident-1', 'user-1', 'mem-1', 'Identity Description', 'mentor', 'friend', 'person', ARRAY['i1'], now())"#,
        r#"INSERT INTO user_memories_experiences (id, user_id, user_memory_id, type, situation, reasoning, possible_outcome, action, key_learning, tags)
           VALUES ('exp-1', 'user-1', 'mem-1', 'lesson', 'Situation', 'Reasoning', 'Outcome', 'Action', 'Key Learning', ARRAY['e1'])"#,
        r#"INSERT INTO user_memory_persona_documents (id, user_id, profile, tagline, persona, version)
           VALUES ('persona-1', 'user-1', 'default', 'Tagline', 'Persona body', 2)"#,
        r#"INSERT INTO chat_groups (id, user_id, title, description, content, group_id, visibility, workspace_id)
           VALUES ('chat-group-1', 'user-1', 'Chat Title', 'Chat Description', 'Chat Content', 'group-1', 'public', 'ws-1')"#,
        r#"INSERT INTO documents (id, title, content, file_type, total_char_count, total_line_count, source_type, source, file_id, knowledge_base_id, user_id, visibility, workspace_id, metadata, parent_id, slug, description)
           VALUES ('doc-1', 'Doc Title', 'Doc Content', 'custom/document', 11, 1, 'file', 'path/doc-1', 'file-1', 'kb-1', 'user-1', 'public', 'ws-1', '{}'::jsonb, 'parent-1', 'doc-slug', 'Doc Description')"#,
        r#"INSERT INTO documents (id, title, content, file_type, total_char_count, total_line_count, source_type, source, user_id, metadata)
           VALUES ('doc-agent-share', 'Shared', 'Shared Content', 'custom/document', 14, 1, 'agent', 'agent/path', 'user-1', '{"agentShare":{"shareId":"s"}}'::jsonb)"#,
        r#"INSERT INTO documents (id, title, content, file_type, total_char_count, total_line_count, source_type, source, file_id, user_id, metadata)
           VALUES ('doc-file-shared', 'File Shared', 'File Shared Content', 'custom/document', 19, 1, 'file', 'file/path', 'file-shared', 'user-1', '{}'::jsonb)"#,
        r#"INSERT INTO documents (id, title, content, file_type, total_char_count, total_line_count, source_type, source, user_id, metadata)
           VALUES ('doc-huge', 'Huge', repeat('a', 1000100), 'custom/document', 1000100, 1, 'file', 'huge/path', 'user-1', '{}'::jsonb)"#,
        r#"INSERT INTO messages (id, role, content, summary, user_id, topic_id, agent_id, group_id, session_id, thread_id, workspace_id)
           VALUES ('msg-1', 'assistant', 'Hello world', NULL, 'user-1', 'topic-1', 'agent-1', 'chat-group-1', 'session-1', 'thread-1', 'ws-1')"#,
        r#"INSERT INTO messages (id, role, content, summary, user_id)
           VALUES ('msg-tool', 'tool', 'tool output', NULL, 'user-1')"#,
        r#"INSERT INTO messages (id, role, content, summary, user_id)
           VALUES ('msg-space', 'user', E'   \n\t ', NULL, 'user-1')"#,
        r#"INSERT INTO messages (id, role, content, summary, user_id)
           VALUES ('msg-summary', 'user', '   ', 'meaningful summary', 'user-1')"#,
    ];
    for statement in statements {
        sqlx::query(statement)
            .execute(&db.pool)
            .await
            .unwrap_or_else(|error| panic!("seed statement failed: {statement}\n{error}"));
    }
}

fn only<'a>(documents: &'a [lobe_fts_sync::ProjectedDocument], id: &str) -> &'a Value {
    let matches: Vec<&lobe_fts_sync::ProjectedDocument> = documents
        .iter()
        .filter(|document| document.id == id)
        .collect();
    assert_eq!(matches.len(), 1, "expected exactly one document for {id}");
    &matches[0].source
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn projection_builds_documents_for_all_entities_with_filters_and_derived_fields() {
    let db = TestDatabase::create().await;
    seed_source_rows(&db).await;
    let source = PgProjectionSource::new(db.pool.clone());

    let agents = source
        .build_by_ids(Entity::Agents, &ids(&["agent-1"]))
        .await
        .unwrap();
    let agent = only(&agents, "agent-1");
    assert_eq!(agent["title"], "Agent Title");
    assert_eq!(agent["tags"], serde_json::json!(["tag-a", "tag-b"]));
    assert_eq!(agent["virtual"], true);
    assert_eq!(agent["workspace_id"], "ws-1");
    assert!(agent["created_at"].is_string());

    let topics = source
        .build_by_ids(Entity::Topics, &ids(&["topic-1"]))
        .await
        .unwrap();
    assert_eq!(only(&topics, "topic-1")["content"], "Topic Content");
    assert_eq!(only(&topics, "topic-1")["status"], "active");

    let files = source
        .build_by_ids(Entity::Files, &ids(&["file-1", "file-shared"]))
        .await
        .unwrap();
    assert_eq!(files.len(), 1, "agent-share files must be omitted");
    let file = only(&files, "file-1");
    assert_eq!(file["name"], "report.pdf");
    assert_eq!(
        file["knowledge_base_ids"],
        serde_json::json!(["kb-1", "kb-2"])
    );

    let kbs = source
        .build_by_ids(Entity::KnowledgeBases, &ids(&["kb-1"]))
        .await
        .unwrap();
    assert_eq!(only(&kbs, "kb-1")["is_public"], false);
    assert_eq!(only(&kbs, "kb-1")["name"], "Knowledge One");

    let memories = source
        .build_by_ids(Entity::UserMemories, &ids(&["mem-1"]))
        .await
        .unwrap();
    let memory = only(&memories, "mem-1");
    assert_eq!(memory["tags"], serde_json::json!(["m1", "m2"]));
    assert_eq!(memory["details"], "Mem Details");

    let chat_groups = source
        .build_by_ids(Entity::ChatGroups, &ids(&["chat-group-1"]))
        .await
        .unwrap();
    assert_eq!(
        only(&chat_groups, "chat-group-1")["content"],
        "Chat Content"
    );

    let contexts = source
        .build_by_ids(Entity::MemoryContexts, &ids(&["ctx-1"]))
        .await
        .unwrap();
    let context = only(&contexts, "ctx-1");
    assert_eq!(context["user_memory_ids"], serde_json::json!(["mem-1"]));
    assert_eq!(
        context["parent_memory_categories"],
        serde_json::json!(["concept"])
    );
    assert_eq!(context["parent_tags"], serde_json::json!(["m1", "m2"]));
    assert_eq!(
        context["parent_text"],
        serde_json::json!(["Mem Title Mem Summary Mem Details"])
    );
    assert_eq!(context["tags"], serde_json::json!(["c1"]));

    let preferences = source
        .build_by_ids(Entity::MemoryPreferences, &ids(&["pref-1"]))
        .await
        .unwrap();
    let preference = only(&preferences, "pref-1");
    assert_eq!(preference["parent_title"], "Mem Title");
    assert_eq!(
        preference["parent_memory_categories"],
        serde_json::json!(["concept"])
    );
    assert_eq!(preference["conclusion_directives"], "prefer direct answers");

    let activities = source
        .build_by_ids(Entity::MemoryActivities, &ids(&["act-1"]))
        .await
        .unwrap();
    let activity = only(&activities, "act-1");
    assert_eq!(activity["parent_title"], "Mem Title");
    assert_eq!(activity["narrative"], "Activity Narrative");
    assert!(activity["starts_at"].is_string());
    assert!(activity["ends_at"].is_string());

    let identities = source
        .build_by_ids(Entity::MemoryIdentities, &ids(&["ident-1"]))
        .await
        .unwrap();
    let identity = only(&identities, "ident-1");
    assert_eq!(identity["relationship"], "friend");
    assert_eq!(identity["parent_tags"], serde_json::json!(["m1", "m2"]));

    let experiences = source
        .build_by_ids(Entity::MemoryExperiences, &ids(&["exp-1"]))
        .await
        .unwrap();
    let experience = only(&experiences, "exp-1");
    assert_eq!(experience["action"], "Action");
    assert_eq!(experience["key_learning"], "Key Learning");
    assert_eq!(experience["parent_title"], "Mem Title");

    let personas = source
        .build_by_ids(Entity::PersonaDocuments, &ids(&["persona-1"]))
        .await
        .unwrap();
    let persona = only(&personas, "persona-1");
    assert_eq!(persona["persona"], "Persona body");
    assert_eq!(persona["version"], 2);

    let documents = source
        .build_by_ids(
            Entity::Documents,
            &ids(&["doc-1", "doc-agent-share", "doc-file-shared", "doc-huge"]),
        )
        .await
        .unwrap();
    assert_eq!(
        documents.len(),
        2,
        "agent-share documents and file references must be omitted"
    );
    let document = only(&documents, "doc-1");
    assert_eq!(document["content"], "Doc Content");
    assert_eq!(
        document["knowledge_base_ids"],
        serde_json::json!(["kb-1", "kb-2"])
    );
    assert_eq!(document["parent_id"], "parent-1");
    let huge = only(&documents, "doc-huge");
    assert_eq!(
        huge["content"].as_str().unwrap().chars().count(),
        1_000_000,
        "documents.content must be truncated to the baseline 1,000,000 character prefix"
    );

    let messages = source
        .build_by_ids(
            Entity::Messages,
            &ids(&["msg-1", "msg-tool", "msg-space", "msg-summary"]),
        )
        .await
        .unwrap();
    assert_eq!(
        messages
            .iter()
            .map(|document| document.id.as_str())
            .collect::<Vec<_>>(),
        vec!["msg-1", "msg-summary"],
        "tool messages and non-searchable whitespace content must be omitted"
    );
    let message = only(&messages, "msg-1");
    assert_eq!(message["content"], "Hello world");
    assert_eq!(message["role"], "assistant");
    assert_eq!(
        only(&messages, "msg-summary")["summary"],
        "meaningful summary"
    );

    println!("[lobe-fts-sync test] projection documents verified for 14 entities");
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 2)]
async fn projection_build_batch_paginates_by_id_and_deduplicates_ids() {
    let db = TestDatabase::create().await;
    for id in ["a-3", "a-1", "a-5", "a-2", "a-4"] {
        sqlx::query("INSERT INTO agents (id, user_id, title) VALUES ($1, 'user-1', $1)")
            .bind(id)
            .execute(&db.pool)
            .await
            .unwrap();
    }
    let source = PgProjectionSource::new(db.pool.clone());

    let first = source.build_batch(Entity::Agents, None, 2).await.unwrap();
    assert_eq!(
        first
            .iter()
            .map(|document| document.id.as_str())
            .collect::<Vec<_>>(),
        vec!["a-1", "a-2"]
    );
    let second = source
        .build_batch(Entity::Agents, Some("a-2"), 2)
        .await
        .unwrap();
    assert_eq!(
        second
            .iter()
            .map(|document| document.id.as_str())
            .collect::<Vec<_>>(),
        vec!["a-3", "a-4"]
    );
    let third = source
        .build_batch(Entity::Agents, Some("a-4"), 2)
        .await
        .unwrap();
    assert_eq!(
        third
            .iter()
            .map(|document| document.id.as_str())
            .collect::<Vec<_>>(),
        vec!["a-5"]
    );
    assert!(source
        .build_batch(Entity::Agents, Some("a-5"), 2)
        .await
        .unwrap()
        .is_empty());
    assert!(source
        .build_batch(Entity::Agents, None, 0)
        .await
        .unwrap()
        .is_empty());

    let deduped = source
        .build_by_ids(Entity::Agents, &ids(&["a-2", "a-2", "", "missing"]))
        .await
        .unwrap();
    assert_eq!(deduped.len(), 1);
    assert_eq!(deduped[0].id, "a-2");
    assert!(source
        .build_by_ids(Entity::Agents, &[])
        .await
        .unwrap()
        .is_empty());
    db.cleanup().await;
}
