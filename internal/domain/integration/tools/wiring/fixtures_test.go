package wiring_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
)

const (
	wsOne = "ws_tools_one"
	wsTwo = "ws_tools_two"

	aliceID = "user_alice"
	bobID   = "user_bob"
	carolID = "user_carol"
	daveID  = "user_dave"

	agentOneID = "agt_tools_one"
	agentTwoID = "agt_tools_two"

	labelGroupTypeID   = "11111111-1111-4111-8111-111111111111"
	labelBugID         = "22222222-2222-4222-8222-222222222222"
	labelFrontendID    = "33333333-3333-4333-8333-333333333333"
	channelOneID       = "chn_tools_one"
	channelPrivateID   = "chn_tools_private"
	kbWorkspaceID      = "kb_tools_workspace"
	kbRestrictedID     = "kb_tools_restricted"
	kbPersonalID       = "kb_tools_personal"
	fileWorkspaceID    = "file_tools_workspace"
	fileRestrictedID   = "file_tools_restricted"
	filePersonalID     = "file_tools_personal"
	documentWorkspace  = "docs_tools_workspace"
	documentReadID     = "docs_tools_read"
	documentPersonalID = "docs_tools_personal"
)

func resetTables(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE
		widget_runs,
		widget_versions,
		widgets,
		dashboard_items,
		dashboards,
		artboard_comments,
		artboard_edges,
		artboard_boards,
		artboard_rounds,
		artboard_groups,
		artboard_pages,
		artboards,
		agent_documents,
		agent_skill_bindings,
		agent_skill_versions,
		agent_skills,
		agent_delivery_works,
		project_works,
		work_versions,
		works,
		workspace_audit_logs,
		project_chat_groups,
		project_agents,
		project_sites,
		project_completion_reviews,
		project_knowledge_bases,
		project_environments,
		project_working_directories,
		project_members,
		projects,
		environments,
		devices,
		chat_groups_agents,
		chat_groups,
		topic_documents,
		topics,
		briefs,
		user_installed_plugins,
		ai_models,
		ai_providers,
		user_memories_operations,
		user_memories_context_projects,
		user_memories_contexts,
		user_memories_activities,
		user_memories_identities,
		user_memories_preferences,
		user_memories_edges,
		user_memories_entity_names,
		user_memories_entities,
		user_memories_dossiers,
		user_memories_experiences,
		user_memory_persona_document_histories,
		user_memory_persona_documents,
		user_memories,
		goal_traces,
		goal_subscriptions,
		goal_shares,
		goal_events,
		goal_node_decisions,
		goal_node_work_versions,
		goal_edges,
		goal_nodes,
		goals,
		task_activities,
		task_comments,
		task_dependencies,
		task_label_links,
		task_labels,
		tasks,
		resource_permissions,
		rbac_user_roles,
		rbac_role_permissions,
		rbac_roles,
		rbac_permissions,
		channel_message_reactions,
		channel_message_pins,
		channel_message_favorites,
		channel_messages,
		channel_threads,
		channel_members,
		channels,
		embeddings,
		file_chunks,
		document_chunks,
		chunks,
		knowledge_base_files,
		documents,
		files,
		global_files,
		knowledge_bases,
		workspace_members,
		workspaces,
		agents,
		users
		RESTART IDENTITY CASCADE`)
}

func execSQL(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := pgtest.DB.ExecContext(context.Background(), query, args...); err != nil {
		t.Fatalf("exec fixture query: %v\nquery: %s\nargs: %#v", err, query, args)
	}
}

func queryCount(t *testing.T, query string, args ...any) int {
	t.Helper()
	var count int
	if err := pgtest.DB.QueryRowContext(context.Background(), query, args...).Scan(&count); err != nil {
		t.Fatalf("count fixture query: %v\nquery: %s", err, query)
	}
	return count
}

func ptrString(value string) *string {
	return &value
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func jsonArg(t *testing.T, value any) any {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("encode json fixture: %v", err)
	}
	return string(encoded)
}

func seedUser(t *testing.T, id string) {
	t.Helper()
	execSQL(t, `INSERT INTO users (id) VALUES ($1) ON CONFLICT (id) DO NOTHING`, id)
}

func seedWorkspace(t *testing.T, id, ownerID string) {
	t.Helper()
	seedUser(t, ownerID)
	execSQL(t, `INSERT INTO workspaces (id, slug, name, primary_owner_id)
		VALUES ($1, $2, $3, $4)`,
		id, "slug-"+id, "Workspace "+id, ownerID)
	execSQL(t, `INSERT INTO workspace_members (workspace_id, user_id, role)
		VALUES ($1, $2, 'owner')`, id, ownerID)
}

func addWorkspaceMember(t *testing.T, workspaceID, userID, role string) {
	t.Helper()
	seedUser(t, userID)
	execSQL(t, `INSERT INTO workspace_members (workspace_id, user_id, role)
		VALUES ($1, $2, $3)`, workspaceID, userID, role)
}

func seedAgent(t *testing.T, id, ownerID string, workspaceID *string, visibility string) {
	t.Helper()
	if visibility == "" {
		visibility = "public"
	}
	execSQL(t, `INSERT INTO agents (id, slug, title, user_id, workspace_id, visibility)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		id, "agent-"+id, "Agent "+id, ownerID, nullableStringPtr(workspaceID), visibility)
}

func nullableStringPtr(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func seedKnowledgeBase(
	t *testing.T,
	id, name, ownerID string,
	workspaceID *string,
	visibility string,
) {
	t.Helper()
	if visibility == "" {
		visibility = "public"
	}
	execSQL(t, `INSERT INTO knowledge_bases
		(id, name, user_id, workspace_id, visibility)
		VALUES ($1, $2, $3, $4, $5)`,
		id, name, ownerID, nullableStringPtr(workspaceID), visibility)
}

func seedFile(
	t *testing.T,
	id, name, ownerID string,
	workspaceID *string,
	visibility string,
) {
	t.Helper()
	if visibility == "" {
		visibility = "public"
	}
	execSQL(t, `INSERT INTO files
		(id, user_id, file_type, name, size, url, workspace_id, visibility)
		VALUES ($1, $2, 'text/markdown', $3, 128, $4, $5, $6)`,
		id, ownerID, name, "https://files.example/"+id,
		nullableStringPtr(workspaceID), visibility)
}

func seedDocument(
	t *testing.T,
	id, title, content, ownerID string,
	workspaceID, knowledgeBaseID, fileID string,
) {
	t.Helper()
	lines := 1
	if content != "" {
		lines = 1
		for i := 0; i < len(content); i++ {
			if content[i] == '\n' {
				lines++
			}
		}
	}
	execSQL(t, `INSERT INTO documents (
			id, user_id, workspace_id, knowledge_base_id, file_id, file_type,
			title, filename, content, slug, source, source_type, visibility,
			total_char_count, total_line_count
		) VALUES (
			$1, $2, $3, $4, $5, 'custom/document',
			$6, $6, $7, $1, 'document', 'api', 'public',
			$8, $9
		)`,
		id, ownerID, nullableString(workspaceID), nullableString(knowledgeBaseID),
		nullableString(fileID), title, content, len([]rune(content)), lines)
}

func linkKnowledgeBaseFile(
	t *testing.T,
	knowledgeBaseID, fileID, ownerID string,
	workspaceID *string,
) {
	t.Helper()
	execSQL(t, `INSERT INTO knowledge_base_files
		(knowledge_base_id, file_id, user_id, workspace_id)
		VALUES ($1, $2, $3, $4)`,
		knowledgeBaseID, fileID, ownerID, nullableStringPtr(workspaceID))
}

func seedTaskLabel(
	t *testing.T,
	id, name, ownerID string,
	workspaceID *string,
	parentID *string,
	isGroup bool,
) {
	t.Helper()
	execSQL(t, `INSERT INTO task_labels
		(id, user_id, workspace_id, parent_id, is_group, name)
		VALUES ($1::uuid, $2, $3, $4::uuid, $5, $6)`,
		id, ownerID, nullableStringPtr(workspaceID),
		nullableStringPtr(parentID), isGroup, name)
}

func seedChannel(
	t *testing.T,
	id, title, ownerID string,
	workspaceID *string,
	platform string,
	memberIDs ...string,
) {
	t.Helper()
	metadata := map[string]any{}
	if platform != "" {
		metadata["platform"] = platform
	}
	execSQL(t, `INSERT INTO channels
		(id, user_id, workspace_id, title, visibility, metadata)
		VALUES ($1, $2, $3, $4, 'public', $5::jsonb)`,
		id, ownerID, nullableStringPtr(workspaceID), title, jsonArg(t, metadata))
	execSQL(t, `INSERT INTO channel_members
		(channel_id, actor_type, user_id, role, status)
		VALUES ($1, 'user', $2, 'owner', 'active')`, id, ownerID)
	for _, memberID := range memberIDs {
		execSQL(t, `INSERT INTO channel_members
			(channel_id, actor_type, user_id, role, status)
			VALUES ($1, 'user', $2, 'member', 'active')`, id, memberID)
	}
}

func seedRestrictedKnowledgeBase(
	t *testing.T,
	workspaceID, knowledgeBaseID, fileID, ownerID string,
) {
	t.Helper()
	seedKnowledgeBase(t, knowledgeBaseID, "Shared Restricted", ownerID, ptrString(workspaceID), "public")
	seedFile(t, fileID, "restricted.md", ownerID, ptrString(workspaceID), "public")
	linkKnowledgeBaseFile(t, knowledgeBaseID, fileID, ownerID, ptrString(workspaceID))
	execSQL(t, `INSERT INTO resource_permissions
		(resource_type, resource_id, workspace_id, access_level, user_id)
		VALUES ('knowledgeBase', $1, $2, 'use', NULL)`,
		knowledgeBaseID, workspaceID)
}

func seedSecondBatchProject(
	t *testing.T,
	id, ownerID string,
	workspaceID *string,
	visibility string,
) {
	t.Helper()
	if visibility == "" {
		visibility = "public"
	}
	execSQL(t, `INSERT INTO projects (id, slug, name, user_id, workspace_id, visibility)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		id, "prj-"+id, "Project "+id, ownerID, nullableStringPtr(workspaceID), visibility)
}

func seedDevices(t *testing.T, deviceUUID, hardwareID, ownerID string, workspaceID *string) {
	t.Helper()
	execSQL(t, `INSERT INTO devices (
			id, user_id, device_id, identity_source, hostname, platform,
			friendly_name, workspace_id, last_seen_at, visibility
		) VALUES ($1::uuid, $2, $3, 'device', $4, 'linux', $4, $5, now(), 'public')`,
		deviceUUID, ownerID, hardwareID, "device-"+hardwareID,
		nullableStringPtr(workspaceID))
}

func seedSecondBatchTopic(t *testing.T, id, ownerID string, workspaceID *string, projectID string) {
	t.Helper()
	execSQL(t, `INSERT INTO topics (id, user_id, workspace_id, title, project_id)
		VALUES ($1, $2, $3, $4, $5)`,
		id, ownerID, nullableStringPtr(workspaceID), "Topic "+id, nullableString(projectID))
}

func seedProviderModel(
	t *testing.T,
	providerID, modelID, ownerID string,
	workspaceID *string,
) {
	t.Helper()
	execSQL(t, `INSERT INTO ai_providers (id, name, user_id, workspace_id, enabled, sort)
		VALUES ($1, $2, $3, $4, true, 1)`,
		providerID, "Provider "+providerID, ownerID, nullableStringPtr(workspaceID))
	execSQL(t, `INSERT INTO ai_models (
			id, display_name, provider_id, type, user_id, workspace_id, enabled, abilities
		) VALUES ($1, $2, $3, 'chat', $4, $5, true, '{"functionCall":true}'::jsonb)`,
		modelID, "Model "+modelID, providerID, ownerID, nullableStringPtr(workspaceID))
}

func seedInstalledPlugin(
	t *testing.T,
	identifier, ownerID string,
	workspaceID *string,
) {
	t.Helper()
	execSQL(t, `INSERT INTO user_installed_plugins (
			user_id, identifier, type, manifest, workspace_id
		) VALUES ($1, $2, 'plugin', '{}'::jsonb, $3)`,
		ownerID, identifier, nullableStringPtr(workspaceID))
}

func seedProject(
	t *testing.T,
	id, name, ownerID string,
	workspaceID *string,
) {
	t.Helper()
	execSQL(t, `INSERT INTO projects
		(id, slug, name, status, user_id, workspace_id, visibility)
		VALUES ($1, $2, $3, 'backlog', $4, $5, 'public')`,
		id, "project-"+id, name, ownerID, nullableStringPtr(workspaceID))
}

func seedTopic(
	t *testing.T,
	id, title, ownerID string,
	workspaceID *string,
	projectID *string,
) {
	t.Helper()
	execSQL(t, `INSERT INTO topics
		(id, user_id, title, workspace_id, visibility, project_id)
		VALUES ($1, $2, $3, $4, 'public', $5)`,
		id, ownerID, title, nullableStringPtr(workspaceID), nullableStringPtr(projectID))
}

func seedTask(
	t *testing.T,
	id, identifier, ownerID string,
	workspaceID, projectID *string,
) {
	t.Helper()
	execSQL(t, `INSERT INTO tasks
		(id, identifier, seq, created_by_user_id, instruction, status,
		 workspace_id, visibility, project_id)
		VALUES ($1, $2, 1, $3, 'task instruction', 'backlog', $4, 'public', $5)`,
		id, identifier, ownerID, nullableStringPtr(workspaceID), nullableStringPtr(projectID))
}

func seedParsedFileCache(
	t *testing.T,
	id, fileID, title, content, ownerID string,
	workspaceID *string,
	originalCharCount *float64,
) {
	t.Helper()
	metadata := map[string]any{}
	if originalCharCount != nil {
		metadata["originalCharCount"] = *originalCharCount
	}
	lines := 1
	for index := 0; index < len(content); index++ {
		if content[index] == '\n' {
			lines++
		}
	}
	execSQL(t, `INSERT INTO documents (
			id, user_id, workspace_id, file_id, file_type, title, filename,
			content, slug, source, source_type, visibility, metadata,
			total_char_count, total_line_count
		) VALUES (
			$1, $2, $3, $4, 'text/markdown', $5, $5, $6, $1, 'file', 'file',
			'public', $7::jsonb, $8, $9
		)`,
		id, ownerID, nullableStringPtr(workspaceID), fileID, title, content,
		jsonArg(t, metadata), len([]rune(content)), lines)
}
