package api_test

import (
	"context"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
)

const (
	wsOne       = "ws_agent_api_one"
	wsTwo       = "ws_agent_api_two"
	missingUUID = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
)

func resetDatabase(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE
		global_files,
		file_uploads,
		async_tasks,
		embeddings,
		document_chunks,
		file_chunks,
		chunks,
		custom_emojis,
		works,
		work_versions,
		user_connector_tools,
		user_connectors,
		inbound_webhooks,
		expertise_hits,
		expertise_lesson_revisions,
		expertise_lessons,
		expertise_runs,
		expertise_insights,
		expertise_domain_snapshots,
		expertise_bindings,
		expertise_domains,
		document_histories,
		knowledge_base_files,
		knowledge_bases,
		agents_knowledge_bases,
		agents_files,
		topic_documents,
		task_documents,
		resource_permissions,
		resource_transfer_requests,
		agent_eval_memories,
		agent_eval_run_topics,
		agent_eval_runs,
		agent_eval_test_cases,
		agent_eval_environments,
		agent_eval_experiment_benchmarks,
		agent_eval_experiments,
		agent_eval_datasets,
		agent_eval_benchmarks,
		agent_intervention_resolutions,
		agent_interventions,
		agent_history_job_topics,
		agent_history_job_groups,
		agent_history_job_agents,
		agent_history_jobs,
		agent_quota_usage_ledger,
		agent_quota_calibrations,
		agent_quota_snapshots,
		agent_quota_windows,
		agent_bot_providers,
		agent_cron_jobs,
		agent_account_bindings,
		agent_provider_accounts,
		agent_operations,
		project_agents,
		tasks,
		projects,
		topic_comments,
		topic_comment_mentions,
		devices,
		chat_groups_agents,
		chat_groups,
		topics,
		messages,
		sessions,
		agent_accounts,
		agent_label_assignments,
		agent_labels,
		agent_share_grants,
		agent_shares,
		agent_documents,
		documents,
		files,
		agents,
		workspace_members,
		workspaces,
		users
		RESTART IDENTITY CASCADE`)
}

func execSQL(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := pgtest.DB.ExecContext(context.Background(), query, args...); err != nil {
		t.Fatalf("exec fixture query: %v\nquery: %s\nargs: %#v", err, query, args)
	}
}

func insertUser(t *testing.T, id string) {
	t.Helper()
	execSQL(t, `INSERT INTO users (id, username, full_name, avatar) VALUES ($1, $2, $3, $4)`,
		id, id+"_name", "Full "+id, "https://avatar/"+id)
}

func insertWorkspace(t *testing.T, id string) {
	t.Helper()
	ownerID := "owner_" + id
	execSQL(t, `INSERT INTO users (id) VALUES ($1) ON CONFLICT (id) DO NOTHING`, ownerID)
	execSQL(t, `INSERT INTO workspaces (id, slug, name, primary_owner_id) VALUES ($1, $2, $3, $4)`,
		id, "slug-"+id, "Workspace "+id, ownerID)
}

func insertWorkspaceMember(t *testing.T, workspaceID, userID, role string) {
	t.Helper()
	execSQL(t, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1, $2, $3)`,
		workspaceID, userID, role)
}

func insertRawAgent(t *testing.T, id, userID string, workspaceID *string, visibility, slug string, virtual bool) {
	t.Helper()
	execSQL(t, `INSERT INTO agents (id, user_id, workspace_id, visibility, slug, virtual, title)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		id, userID, workspaceID, visibility, slug, virtual, "Raw "+id)
}

func insertProviderAccount(t *testing.T, id, userID string, workspaceID *string, provider, visibility string) {
	t.Helper()
	execSQL(t, `INSERT INTO agent_provider_accounts (id, user_id, workspace_id, provider, visibility)
		VALUES ($1::uuid, $2, $3, $4, $5)`,
		id, userID, workspaceID, provider, visibility)
}

func insertDevice(t *testing.T, id, userID string, workspaceID *string, visibility string) {
	t.Helper()
	execSQL(t, `INSERT INTO devices (
		id, user_id, device_id, identity_source, workspace_id, visibility
	) VALUES ($1::uuid, $2, $3, 'test', $4, $5)`,
		id, userID, "dev_"+id, workspaceID, visibility)
}

func insertTopic(t *testing.T, id, userID string, workspaceID *string, agentID *string, visibility *string) {
	t.Helper()
	execSQL(t, `INSERT INTO topics (id, user_id, workspace_id, agent_id, title, visibility)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		id, userID, workspaceID, agentID, "Topic "+id, visibility)
}

func insertMessage(t *testing.T, id, userID string, workspaceID *string, topicID, agentID *string) {
	t.Helper()
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, workspace_id, topic_id, agent_id)
		VALUES ($1, 'user', 'hello', $2, $3, $4, $5)`,
		id, userID, workspaceID, topicID, agentID)
}

func insertOperation(t *testing.T, id, userID string, workspaceID *string) {
	t.Helper()
	execSQL(t, `INSERT INTO agent_operations (id, user_id, workspace_id, status)
		VALUES ($1, $2, $3, 'completed')`,
		id, userID, workspaceID)
}

func insertGroup(t *testing.T, id, userID string, workspaceID *string, visibility string) {
	t.Helper()
	execSQL(t, `INSERT INTO chat_groups (id, user_id, workspace_id, title, visibility)
		VALUES ($1, $2, $3, $4, $5)`,
		id, userID, workspaceID, "Group "+id, visibility)
}

func insertSession(t *testing.T, id, userID string, workspaceID *string) {
	t.Helper()
	execSQL(t, `INSERT INTO sessions (id, slug, user_id, workspace_id)
		VALUES ($1, $2, $3, $4)`,
		id, "slug-"+id, userID, workspaceID)
}

func countRows(t *testing.T, query string, args ...any) int {
	t.Helper()
	var count int
	if err := pgtest.DB.QueryRowContext(context.Background(), query, args...).Scan(&count); err != nil {
		t.Fatalf("count query: %v\nquery: %s", err, query)
	}
	return count
}

func queryString(t *testing.T, query string, args ...any) string {
	t.Helper()
	var value string
	if err := pgtest.DB.QueryRowContext(context.Background(), query, args...).Scan(&value); err != nil {
		t.Fatalf("query string: %v\nquery: %s", err, query)
	}
	return value
}

func strPtr(value string) *string { return &value }
func boolPtr(value bool) *bool    { return &value }
