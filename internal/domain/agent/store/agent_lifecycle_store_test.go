package store_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func insertSessionRow(t *testing.T, id, userID string, workspaceID any, groupID any) {
	t.Helper()
	execSQL(t, `INSERT INTO sessions (id, slug, user_id, workspace_id, group_id)
		VALUES ($1, $2, $3, $4, $5)`, id, id, userID, workspaceID, groupID)
}

func insertAgentSessionLink(t *testing.T, agentID, sessionID, userID string, workspaceID any) {
	t.Helper()
	execSQL(t, `INSERT INTO agents_to_sessions (agent_id, session_id, user_id, workspace_id)
		VALUES ($1, $2, $3, $4)`, agentID, sessionID, userID, workspaceID)
}

func insertTopicRow(
	t *testing.T,
	id, userID string,
	agentID, sessionID, projectID any,
	workspaceID any,
	title string,
) {
	t.Helper()
	execSQL(t, `INSERT INTO topics
		(id, user_id, agent_id, session_id, project_id, workspace_id, title, visibility)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 'public')`,
		id, userID, agentID, sessionID, projectID, workspaceID, title)
}

func insertMessageRow(
	t *testing.T,
	id, role, content, userID string,
	agentID, topicID, sessionID, workspaceID any,
) {
	t.Helper()
	execSQL(t, `INSERT INTO messages
		(id, role, content, user_id, agent_id, topic_id, session_id, workspace_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		id, role, content, userID, agentID, topicID, sessionID, workspaceID)
}

func insertDeviceRow(t *testing.T, userID, deviceID, workspaceID, visibility string) {
	t.Helper()
	execSQL(t, `INSERT INTO devices (user_id, device_id, identity_source, workspace_id, visibility)
		VALUES ($1, $2, 'cli', $3, $4)`, userID, deviceID, workspaceID, visibility)
}

func insertProjectRow(t *testing.T, id, userID string, workspaceID any) {
	t.Helper()
	execSQL(t, `INSERT INTO projects (id, name, user_id, workspace_id)
		VALUES ($1, $2, $3, $4)`, id, id, userID, workspaceID)
}

func scalarString(t *testing.T, query string, args ...any) string {
	t.Helper()
	var value string
	if err := pgtest.DB.QueryRowContext(context.Background(), query, args...).Scan(&value); err != nil {
		t.Fatalf("scalar query: %v\nquery: %s", err, query)
	}
	return value
}

func nullableScalarString(t *testing.T, query string, args ...any) *string {
	t.Helper()
	var value sql.NullString
	if err := pgtest.DB.QueryRowContext(context.Background(), query, args...).Scan(&value); err != nil {
		t.Fatalf("nullable scalar query: %v\nquery: %s", err, query)
	}
	if !value.Valid {
		return nil
	}
	copied := value.String
	return &copied
}

func TestAgentStoreTransferCascadesAndSlugCollision(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertDeviceRow(t, "bob", "dev_public", wsOne, "public")
	insertDeviceRow(t, "alice", "dev_alice", wsOne, "private")
	insertDeviceRow(t, "bob", "dev_bob", wsOne, "private")

	clock := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	ctx := context.Background()
	alicePersonal := newPersonalAgentStore("alice", &clock)
	aliceWorkspace := newWorkspaceAgentStore("alice", wsOne, &clock)
	execSQL(t, `INSERT INTO session_groups (id, name, user_id)
		VALUES ('session-group', 'Agent Group', 'alice'), ('legacy-group', 'Legacy', 'alice')`)
	insertProjectRow(t, "proj-1", "alice", nil)
	if _, err := aliceWorkspace.Create(ctx, store.CreateAgentInput{
		ID: "agt_existing", Slug: strPtr("shared"), Title: strPtr("Existing"),
		Visibility: "public",
	}); err != nil {
		t.Fatalf("create target slug collision: %v", err)
	}

	source, err := alicePersonal.Create(ctx, store.CreateAgentInput{
		ID:             "agt_move",
		Slug:           strPtr("shared"),
		Title:          strPtr("Mover"),
		Tags:           []string{"one"},
		Pinned:         boolPtr(true),
		SessionGroupID: strPtr("session-group"),
		AgencyConfig: map[string]any{
			"boundDeviceId":                  "dev_bob",
			"executionTarget":                "device",
			"executionTargetSelectionPolicy": "fixed",
			"workingDirByDevice": map[string]any{
				"dev_public": "/public",
				"dev_alice":  "/alice",
				"dev_bob":    "/bob",
			},
		},
		Visibility: "private",
	})
	if err != nil {
		t.Fatalf("create personal source agent: %v", err)
	}

	insertSessionRow(t, "sess_move", "alice", nil, "legacy-group")
	insertSessionRow(t, "sess_held", "alice", nil, nil)
	insertAgentSessionLink(t, source.ID, "sess_move", "alice", nil)
	insertAgentSessionLink(t, source.ID, "sess_held", "alice", nil)
	insertTopicRow(t, "top_move2", "alice", source.ID, "sess_move", nil, nil, "Moved Topic")
	insertTopicRow(t, "top_move", "alice", source.ID, "sess_held", "proj-1", nil, "Held Session Topic")
	insertTopicRow(t, "top_other", "alice", nil, "sess_held", nil, nil, "Stays Behind")
	insertMessageRow(t, "msg_in_topic", "user", "hello", "alice", source.ID, "top_move2", "sess_move", nil)
	insertMessageRow(t, "msg_topicless", "user", "loose", "alice", source.ID, nil, "sess_held", nil)
	insertMessageRow(t, "msg_stay", "user", "stay", "alice", nil, "top_other", "sess_held", nil)
	execSQL(t, `INSERT INTO message_plugins (id, user_id, workspace_id) VALUES ($1, 'alice', NULL)`,
		"msg_in_topic")
	execSQL(t, `INSERT INTO threads (id, topic_id, user_id, agent_id, type, workspace_id)
		VALUES ('th_move', 'top_move2', 'alice', $1, 'assistant', NULL),
		       ('th_stay', 'top_other', 'alice', $1, 'assistant', NULL)`, source.ID)
	execSQL(t, `INSERT INTO tasks
		(id, identifier, seq, created_by_user_id, created_by_agent_id, assignee_agent_id,
		 instruction, workspace_id, visibility)
		VALUES ('task_1', 'T-9', 9, 'alice', $1, $1, 'first', NULL, 'public'),
		       ('task_2', 'T-10', 10, 'alice', $1, $1, 'second', NULL, 'public')`, source.ID)
	execSQL(t, `INSERT INTO task_dependencies (task_id, depends_on_id, user_id, workspace_id)
		VALUES ('task_1', 'task_2', 'alice', NULL)`)
	execSQL(t, `INSERT INTO task_topics (task_id, user_id, seq, workspace_id)
		VALUES ('task_1', 'alice', 1, NULL)`)
	execSQL(t, `INSERT INTO task_comments (id, task_id, user_id, content, workspace_id)
		VALUES ('tcomment_1', 'task_1', 'alice', 'comment', NULL)`)
	execSQL(t, `INSERT INTO task_activities (task_id, user_id, type, workspace_id)
		VALUES ('task_1', 'alice', 'note', NULL)`)
	execSQL(t, `INSERT INTO briefs
		(id, user_id, task_id, agent_id, type, title, summary, workspace_id)
		VALUES ('brief_task', 'alice', 'task_1', NULL, 'task', 'Task', 'Summary', NULL),
		       ('brief_agent', 'alice', NULL, $1, 'agent', 'Agent', 'Summary', NULL)`, source.ID)
	execSQL(t, `INSERT INTO agent_cron_jobs
		(id, agent_id, user_id, cron_pattern, content, workspace_id)
		VALUES ('cron_1', $1, 'alice', '* * * * *', 'run', NULL)`, source.ID)
	execSQL(t, `INSERT INTO agent_bot_providers
		(agent_id, user_id, platform, application_id, workspace_id)
		VALUES ($1, 'alice', 'discord', 'app-1', NULL)`, source.ID)
	execSQL(t, `INSERT INTO agent_labels (id, name, user_id, workspace_id)
		VALUES ('22222222-2222-2222-2222-222222222222', 'Label', 'alice', NULL)`)
	execSQL(t, `INSERT INTO agent_label_assignments (label_id, agent_id, user_id, workspace_id)
		VALUES ('22222222-2222-2222-2222-222222222222', $1, 'alice', NULL)`, source.ID)
	execSQL(t, `INSERT INTO chat_groups (id, user_id, title) VALUES ('group_1', 'alice', 'Group')`)
	execSQL(t, `INSERT INTO chat_groups_agents (chat_group_id, agent_id, user_id, role)
		VALUES ('group_1', $1, 'alice', 'participant')`, source.ID)

	results, err := alicePersonal.TransferAgents(ctx, store.TransferAgentsInput{
		AgentIDs:          []string{source.ID},
		TargetWorkspaceID: strPtr(wsOne),
		TargetUserID:      "alice",
		TargetVisibility:  "public",
	})
	if err != nil {
		t.Fatalf("TransferAgents: %v", err)
	}
	if len(results) != 1 || results[0].AgentID != source.ID ||
		results[0].Slug == nil || *results[0].Slug != "shared-1" {
		t.Fatalf("transfer result = %#v", results)
	}
	moved := results[0].Agent
	if moved.UserID != "alice" || moved.WorkspaceID == nil || *moved.WorkspaceID != wsOne ||
		moved.Visibility != "public" || moved.Pinned == nil || *moved.Pinned ||
		moved.SessionGroupID != nil {
		t.Fatalf("moved agent = %#v", moved)
	}
	config, ok := moved.AgencyConfig.(map[string]any)
	if !ok {
		t.Fatalf("moved agency config = %#v", moved.AgencyConfig)
	}
	if _, exists := config["boundDeviceId"]; exists {
		t.Fatalf("private foreign bound device survived: %#v", config)
	}
	if config["executionTargetSelectionPolicy"] != "member" {
		t.Fatalf("fixed target was not downgraded: %#v", config)
	}
	working, ok := config["workingDirByDevice"].(map[string]any)
	if !ok || len(working) != 2 || working["dev_public"] != "/public" ||
		working["dev_alice"] != "/alice" || working["dev_bob"] != nil {
		t.Fatalf("working dirs after sanitize = %#v", config["workingDirByDevice"])
	}
	if _, err := aliceWorkspace.GetByID(ctx, source.ID); err != nil {
		t.Fatalf("moved agent not visible in target workspace: %v", err)
	}
	if _, err := alicePersonal.GetByID(ctx, source.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("moved agent still visible in personal scope: %v", err)
	}

	if got := scalarString(t, `SELECT user_id || '|' || workspace_id FROM sessions WHERE id = 'sess_move'`); got != "alice|"+wsOne {
		t.Fatalf("moved session scope = %q", got)
	}
	if got := scalarString(t, `SELECT coalesce(workspace_id, '') || '|' || coalesce(group_id, '') FROM sessions WHERE id = 'sess_move'`); got != wsOne+"|" {
		t.Fatalf("moved session group = %q", got)
	}
	if got := scalarString(t, `SELECT coalesce(workspace_id, '') FROM sessions WHERE id = 'sess_held'`); got != "" {
		t.Fatalf("held session changed workspace = %q", got)
	}
	if got := countRows(t, `SELECT count(*) FROM agents_to_sessions WHERE session_id = 'sess_held'`); got != 0 {
		t.Fatalf("held session link count = %d", got)
	}
	if got := scalarString(t, `SELECT workspace_id FROM agents_to_sessions WHERE session_id = 'sess_move'`); got != wsOne {
		t.Fatalf("moved session link workspace = %q", got)
	}
	if got := scalarString(t, `SELECT user_id || '|' || workspace_id FROM topics WHERE id = 'top_move2'`); got != "alice|"+wsOne {
		t.Fatalf("moved topic scope = %q", got)
	}
	if got := nullableScalarString(t, `SELECT session_id FROM topics WHERE id = 'top_move'`); got != nil {
		t.Fatalf("topic in held session was not detached: %v", *got)
	}
	if got := scalarString(t, `SELECT coalesce(workspace_id, '') FROM topics WHERE id = 'top_other'`); got != "" {
		t.Fatalf("surviving topic workspace = %q", got)
	}
	if got := scalarString(t, `SELECT workspace_id FROM messages WHERE id = 'msg_in_topic'`); got != wsOne {
		t.Fatalf("moved message workspace = %q", got)
	}
	if got := nullableScalarString(t, `SELECT session_id FROM messages WHERE id = 'msg_topicless'`); got != nil {
		t.Fatalf("topicless message in held session was not detached: %v", *got)
	}
	if got := scalarString(t, `SELECT workspace_id FROM messages WHERE id = 'msg_topicless'`); got != wsOne {
		t.Fatalf("topicless message workspace = %q", got)
	}
	if got := scalarString(t, `SELECT workspace_id FROM message_plugins WHERE id = 'msg_in_topic'`); got != wsOne {
		t.Fatalf("message plugin workspace = %q", got)
	}
	if got := scalarString(t, `SELECT workspace_id FROM threads WHERE id = 'th_move'`); got != wsOne {
		t.Fatalf("moved thread workspace = %q", got)
	}
	if got := scalarString(t, `SELECT coalesce(workspace_id, '') || '|' || coalesce(agent_id, '') FROM threads WHERE id = 'th_stay'`); got != "|"+source.ID {
		t.Fatalf("surviving topic thread changed = %q", got)
	}
	if got := scalarString(t, `SELECT workspace_id || '|' || visibility || '|' || identifier FROM tasks WHERE id = 'task_1'`); got != wsOne+"|public|T-1" {
		t.Fatalf("task_1 moved scope = %q", got)
	}
	if got := scalarString(t, `SELECT workspace_id || '|' || visibility || '|' || identifier FROM tasks WHERE id = 'task_2'`); got != wsOne+"|public|T-2" {
		t.Fatalf("task_2 moved scope = %q", got)
	}
	if got := scalarString(t, `SELECT workspace_id || '|' || visibility FROM task_dependencies WHERE task_id = 'task_1'`); got != wsOne+"|public" {
		t.Fatalf("task_dependencies scope = %q", got)
	}
	if got := scalarString(t, `SELECT workspace_id || '|' || visibility FROM task_topics WHERE task_id = 'task_1'`); got != wsOne+"|public" {
		t.Fatalf("task_topics scope = %q", got)
	}
	if got := scalarString(t, `SELECT workspace_id || '|' || visibility FROM task_comments WHERE id = 'tcomment_1'`); got != wsOne+"|public" {
		t.Fatalf("task_comments scope = %q", got)
	}
	if got := scalarString(t, `SELECT workspace_id || '|' || visibility FROM task_activities WHERE task_id = 'task_1' LIMIT 1`); got != wsOne+"|public" {
		t.Fatalf("task_activities scope = %q", got)
	}
	if got := countRows(t, `SELECT count(*) FROM briefs WHERE workspace_id = $1 AND user_id = 'alice'`, wsOne); got != 2 {
		t.Fatalf("moved brief count = %d", got)
	}
	if got := scalarString(t, `SELECT workspace_id FROM agent_cron_jobs WHERE id = 'cron_1'`); got != wsOne {
		t.Fatalf("agent_cron_jobs workspace = %q", got)
	}
	if got := scalarString(t, `SELECT workspace_id FROM agent_bot_providers WHERE agent_id = $1`, source.ID); got != wsOne {
		t.Fatalf("agent_bot_providers workspace = %q", got)
	}
	if got := countRows(t, `SELECT count(*) FROM agent_label_assignments WHERE agent_id = $1`, source.ID); got != 0 {
		t.Fatalf("agent label assignments survived = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM chat_groups_agents WHERE agent_id = $1`, source.ID); got != 0 {
		t.Fatalf("chat group links survived = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM resource_permissions
		WHERE resource_type = 'agent' AND resource_id = $1 AND workspace_id = $2
			AND user_id IS NULL AND access_level = 'edit' AND created_by = 'alice'`,
		source.ID, wsOne); got != 1 {
		t.Fatalf("target permission rows = %d", got)
	}
}

func TestAgentStoreTransferWorkspaceToPersonalRemovesPermissionsAndComments(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "member")
	clock := time.Date(2026, 12, 20, 10, 30, 0, 0, time.UTC)
	ctx := context.Background()
	alice := newWorkspaceAgentStore("alice", wsOne, &clock)

	insertProjectRow(t, "proj-out", "alice", wsOne)
	source, err := alice.Create(ctx, store.CreateAgentInput{
		ID: "agt_out", Slug: strPtr("out"), Title: strPtr("Out"), Visibility: "public",
	})
	if err != nil {
		t.Fatalf("create source: %v", err)
	}
	insertTopicRow(t, "top_out", "alice", source.ID, nil, "proj-out", wsOne, "Outgoing")
	execSQL(t, `INSERT INTO topic_comments
		(id, topic_id, author_user_id, workspace_id, content, client_id)
		VALUES ('comment_out', 'top_out', 'bob', $1, 'hello', 'client-1')`, wsOne)
	execSQL(t, `INSERT INTO topic_comment_mentions
		(comment_id, mentioned_user_id, workspace_id)
		VALUES ('comment_out', 'alice', $1)`, wsOne)
	execSQL(t, `INSERT INTO resource_permissions
		(resource_type, resource_id, workspace_id, access_level, created_by)
		VALUES ('agent', $1, $2, 'edit', 'alice')`, source.ID, wsOne)

	results, err := alice.TransferAgents(ctx, store.TransferAgentsInput{
		AgentIDs:     []string{source.ID},
		TargetUserID: "alice",
	})
	if err != nil {
		t.Fatalf("workspace to personal transfer: %v", err)
	}
	if results[0].Agent.WorkspaceID != nil || results[0].Agent.UserID != "alice" {
		t.Fatalf("moved record = %#v", results[0].Agent)
	}
	if got := countRows(t, `SELECT count(*) FROM resource_permissions WHERE resource_type = 'agent' AND resource_id = $1`, source.ID); got != 0 {
		t.Fatalf("source permissions survived = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM topic_comments WHERE topic_id = 'top_out'`); got != 0 {
		t.Fatalf("personal transfer kept topic comments = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM topic_comment_mentions WHERE comment_id = 'comment_out'`); got != 0 {
		t.Fatalf("personal transfer kept topic comment mentions = %d", got)
	}
	if got := nullableScalarString(t, `SELECT workspace_id FROM topics WHERE id = 'top_out'`); got != nil {
		t.Fatalf("moved topic workspace = %q", *got)
	}
}

func TestAgentStoreTransferGuards(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "member")
	clock := time.Date(2026, 12, 20, 11, 0, 0, 0, time.UTC)
	ctx := context.Background()
	alice := newWorkspaceAgentStore("alice", wsOne, &clock)

	create := func(id, slug string, visibility string, virtual bool) {
		t.Helper()
		if _, err := alice.Create(ctx, store.CreateAgentInput{
			ID: id, Slug: strPtr(slug), Title: strPtr(id),
			Visibility: visibility, Virtual: virtual,
		}); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
	}
	create("agt_shared", "shared", "public", false)
	create("agt_group", "group-owned", "public", true)
	create("agt_job", "pending-transfer", "public", false)
	create("agt_copy", "pending-copy", "public", false)
	create("agt_remap", "pending-remap", "public", false)
	create("agt_foreign", "foreign-topic", "public", false)
	create("agt_rollback", "rollback", "public", false)

	execSQL(t, `INSERT INTO agent_shares (agent_id) VALUES ('agt_shared')`)
	execSQL(t, `INSERT INTO chat_groups (id, user_id, title) VALUES ('group_owned', 'alice', 'Owned')`)
	execSQL(t, `INSERT INTO chat_groups_agents (chat_group_id, agent_id, user_id, role)
		VALUES ('group_owned', 'agt_group', 'alice', 'supervisor')`)
	insertJob := func(id, jobType, payload string) {
		t.Helper()
		execSQL(t, `INSERT INTO agent_history_jobs
			(id, status, type, agent_ids, session_ids, source_user_id, target_user_id, total_topics, payload)
			VALUES ($1, 'pending', $2, '[]'::jsonb, '[]'::jsonb, 'alice', 'alice', 0, $3::jsonb)`,
			id, jobType, payload)
	}
	insertJob("job_transfer", "transfer", `{}`)
	execSQL(t, `INSERT INTO agent_history_job_agents (job_id, agent_id) VALUES ('job_transfer', 'agt_job')`)
	insertJob("job_copy", "copy", `{"agents":[{"newAgentId":"agt_new","sourceAgentId":"agt_copy"}]}`)
	insertJob("job_remap", "transfer", `{"agentIdRemap":[{"newAgentId":"agt_new","sourceAgentId":"agt_remap"}]}`)
	insertTopicRow(t, "top_foreign", "bob", "agt_foreign", nil, nil, wsOne, "Teammate Topic")

	transfer := func(agentID string, rejectForeign bool) error {
		t.Helper()
		_, err := alice.TransferAgents(ctx, store.TransferAgentsInput{
			AgentIDs:             []string{agentID},
			TargetWorkspaceID:    strPtr(wsTwo),
			TargetUserID:         "alice",
			RejectForeignContent: rejectForeign,
		})
		return err
	}
	if err := transfer("agt_shared", false); !errors.Is(err, store.ErrAgentSharedTransfer) {
		t.Fatalf("shared transfer err = %v", err)
	}
	if err := transfer("agt_group", false); !errors.Is(err, store.ErrAgentOwnedGroup) {
		t.Fatalf("group transfer err = %v", err)
	}
	if err := transfer("agt_job", false); !errors.Is(err, store.ErrAgentTransferInProgress) {
		t.Fatalf("pending transfer err = %v", err)
	}
	if err := transfer("agt_copy", false); !errors.Is(err, store.ErrAgentCopyInProgress) {
		t.Fatalf("pending copy err = %v", err)
	}
	if err := transfer("agt_remap", false); !errors.Is(err, store.ErrAgentTransferInProgress) {
		t.Fatalf("pending remap err = %v", err)
	}
	if err := transfer("agt_foreign", true); !errors.Is(err, store.ErrAgentForeignContent) {
		t.Fatalf("foreign content err = %v", err)
	}
	if _, err := alice.TransferAgents(ctx, store.TransferAgentsInput{
		AgentIDs: []string{"agt_rollback", "missing"}, TargetWorkspaceID: strPtr(wsTwo), TargetUserID: "alice",
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("batch missing err = %v", err)
	}
	if got := scalarString(t, `SELECT coalesce(workspace_id, '') FROM agents WHERE id = 'agt_rollback'`); got != wsOne {
		t.Fatalf("failed batch moved first agent to %q", got)
	}
	if _, err := alice.TrashAgents(ctx, []string{"agt_job"}); !errors.Is(err, store.ErrAgentTransferInProgress) {
		t.Fatalf("delete during pending transfer err = %v", err)
	}
	if _, err := alice.TrashAgents(ctx, []string{"agt_copy"}); !errors.Is(err, store.ErrAgentCopyInProgress) {
		t.Fatalf("delete during pending copy err = %v", err)
	}
}

func TestAgentStoreTrashRestorePurgeAndEmpty(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	clock := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	ctx := context.Background()
	alice := newWorkspaceAgentStore("alice", wsOne, &clock)
	bob := newWorkspaceAgentStore("bob", wsOne, &clock)

	insertProjectRow(t, "proj-t1", "alice", wsOne)
	created, err := alice.Create(ctx, store.CreateAgentInput{
		ID: "agt_t1", Slug: strPtr("t1"), Title: strPtr("Role Title"),
		Name: strPtr("Display Name"), Avatar: strPtr("emoji:bot"),
		BackgroundColor: strPtr("#abc"), Visibility: "public",
	})
	if err != nil {
		t.Fatalf("create agt_t1: %v", err)
	}
	if _, err := bob.Create(ctx, store.CreateAgentInput{
		ID: "agt_t2", Slug: strPtr("t2"), Title: strPtr("Second"),
		Visibility: "public",
	}); err != nil {
		t.Fatalf("create agt_t2: %v", err)
	}
	if _, err := alice.Create(ctx, store.CreateAgentInput{
		ID: "agt_private", Slug: strPtr("private"), Title: strPtr("Private"),
		Visibility: "private",
	}); err != nil {
		t.Fatalf("create private: %v", err)
	}
	insertTopicRow(t, "top_t1", "alice", created.ID, nil, "proj-t1", wsOne, "Topic Title")
	insertMessageRow(t, "msg_loose", "user", strings.Repeat("x", 130), "alice", created.ID, nil, nil, wsOne)
	insertMessageRow(t, "msg_inside", "assistant", "inside", "alice", created.ID, "top_t1", nil, wsOne)

	trashed, err := alice.TrashAgents(ctx, []string{created.ID, "agt_t2"})
	if err != nil {
		t.Fatalf("TrashAgents: %v", err)
	}
	if len(trashed) != 2 || trashed[0].ID != created.ID || trashed[1].ID != "agt_t2" ||
		trashed[0].DeletedAt == nil || !trashed[0].DeletedAt.Equal(clock) ||
		trashed[0].IsDeleted == nil || !*trashed[0].IsDeleted {
		t.Fatalf("trashed records = %#v", trashed)
	}
	if _, err := alice.GetByID(ctx, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("trashed agent still live: %v", err)
	}
	rootID := scalarString(t, `SELECT id::text FROM trash_items
		WHERE resource_type = 'agent' AND resource_id = $1 AND root_id IS NULL`, created.ID)
	if got := scalarString(t, `SELECT coalesce(title, '') || '|' || coalesce(meta->>'avatar', '') ||
		'|' || coalesce(meta->>'backgroundColor', '') || '|' || coalesce(meta->>'childCount', '') ||
		'|' || coalesce(meta->>'private', '') || '|' || deleted_by_user_id || '|' || workspace_id
		FROM trash_items WHERE id = $1::uuid`, rootID); got != "Display Name|emoji:bot|#abc|2|false|alice|"+wsOne {
		t.Fatalf("agent trash root = %q", got)
	}
	if got := scalarString(t, `SELECT EXTRACT(EPOCH FROM (expires_at - deleted_at))::bigint::text
		FROM trash_items WHERE id = $1::uuid`, rootID); got != "2592000" {
		t.Fatalf("trash retention = %q", got)
	}
	if got := scalarString(t, `SELECT coalesce(title, '') || '|' || coalesce(project_id, '') || '|' || root_id::text
		FROM trash_items WHERE resource_type = 'topic' AND resource_id = 'top_t1'`); got != "Topic Title|proj-t1|"+rootID {
		t.Fatalf("topic child = %q", got)
	}
	if got := scalarString(t, `SELECT coalesce(length(title), 0) || '|' || coalesce(meta->>'role', '') || '|' || root_id::text
		FROM trash_items WHERE resource_type = 'message' AND resource_id = 'msg_loose'`); got != "120|user|"+rootID {
		t.Fatalf("message child = %q", got)
	}
	if got := countRows(t, `SELECT count(*) FROM trash_items WHERE resource_id = 'msg_inside'`); got != 0 {
		t.Fatalf("message inside topic registered separately = %d", got)
	}

	if _, err := alice.TrashAgents(ctx, []string{created.ID}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second trash err = %v", err)
	}
	restored, err := alice.RestoreAgents(ctx, []string{created.ID})
	if err != nil || len(restored) != 1 || restored[0].DeletedAt != nil || restored[0].IsDeleted != nil {
		t.Fatalf("RestoreAgents = %#v, %v", restored, err)
	}
	if got := nullableScalarString(t, `SELECT is_deleted::text FROM topics WHERE id = 'top_t1'`); got != nil {
		t.Fatalf("topics is_deleted after restore = %q", *got)
	}
	if got := nullableScalarString(t, `SELECT is_deleted::text FROM messages WHERE id = 'msg_loose'`); got != nil {
		t.Fatalf("message is_deleted after restore = %q", *got)
	}
	if got := countRows(t, `SELECT count(*) FROM trash_items WHERE resource_type = 'agent' AND resource_id = $1`, created.ID); got != 0 {
		t.Fatalf("trash root survived restore = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM trash_items WHERE root_id = $1::uuid`, rootID); got != 0 {
		t.Fatalf("trash children survived restore = %d", got)
	}
	if _, err := alice.RestoreAgents(ctx, []string{created.ID}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second restore err = %v", err)
	}

	if _, err := alice.TrashAgents(ctx, []string{created.ID}); err != nil {
		t.Fatalf("re-trash: %v", err)
	}
	purged, err := alice.EmptyTrash(ctx, "alice")
	if err != nil || len(purged) != 2 {
		t.Fatalf("alice EmptyTrash = %#v, %v", purged, err)
	}
	if got := countRows(t, `SELECT count(*) FROM agents WHERE id IN ('agt_t1', 'agt_t2')`); got != 0 {
		t.Fatalf("purged agents remain = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM trash_items WHERE workspace_id = $1`, wsOne); got != 0 {
		t.Fatalf("workspace trash rows remain = %d", got)
	}

	if _, err := alice.TrashAgents(ctx, []string{"agt_private"}); err != nil {
		t.Fatalf("trash private: %v", err)
	}
	if _, err := bob.GetTrashedByIDs(ctx, []string{"agt_private"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob read alice private trash: %v", err)
	}
	if got := scalarString(t, `SELECT meta->>'private' FROM trash_items
		WHERE resource_type = 'agent' AND resource_id = 'agt_private'`); got != "true" {
		t.Fatalf("private trash meta = %q", got)
	}
	if _, err := bob.TrashAgents(ctx, []string{"agt_private"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob trash private err = %v", err)
	}
	if _, err := bob.PurgeAgents(ctx, []string{"agt_private"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob purge private err = %v", err)
	}
	if _, err := alice.PurgeAgents(ctx, []string{"agt_private"}); err != nil {
		t.Fatalf("alice purge private: %v", err)
	}
	if got := countRows(t, `SELECT count(*) FROM agents WHERE id = 'agt_private'`); got != 0 {
		t.Fatalf("purged private remains = %d", got)
	}
}

func TestAgentStoreWorkspaceTrashManagerAndSurvivingTopicDetach(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	clock := time.Date(2026, 12, 20, 13, 0, 0, 0, time.UTC)
	ctx := context.Background()
	alice := newWorkspaceAgentStore("alice", wsOne, &clock)
	bob := newWorkspaceAgentStore("bob", wsOne, &clock)

	for _, id := range []string{"agt_a", "agt_b", "agt_c"} {
		if _, err := alice.Create(ctx, store.CreateAgentInput{
			ID: id, Slug: strPtr(id), Title: strPtr(id), Visibility: "public",
		}); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
	}
	if _, err := alice.Create(ctx, store.CreateAgentInput{
		ID: "agt_p", Slug: strPtr("p"), Title: strPtr("Purge Me"), Visibility: "public",
	}); err != nil {
		t.Fatalf("create agt_p: %v", err)
	}
	insertSessionRow(t, "sess_p", "alice", wsOne, nil)
	insertAgentSessionLink(t, "agt_p", "sess_p", "alice", wsOne)
	insertTopicRow(t, "top_p", "alice", "agt_p", "sess_p", nil, wsOne, "Agent Topic")
	insertTopicRow(t, "top_survive", "alice", nil, nil, nil, wsOne, "Surviving")
	insertMessageRow(t, "msg_survive", "user", "keep", "alice", "agt_p", "top_survive", nil, wsOne)
	insertMessageRow(t, "msg_p_loose", "user", "drop", "alice", "agt_p", nil, nil, wsOne)
	execSQL(t, `INSERT INTO threads (id, topic_id, user_id, agent_id, type, workspace_id)
		VALUES ('th_survive', 'top_survive', 'alice', 'agt_p', 'assistant', $1)`, wsOne)
	execSQL(t, `INSERT INTO resource_permissions
		(resource_type, resource_id, workspace_id, access_level, created_by)
		VALUES ('agent', 'agt_p', $1, 'edit', 'alice')`, wsOne)

	if _, err := bob.TrashAgents(ctx, []string{"agt_a"}); err != nil {
		t.Fatalf("bob trash agt_a: %v", err)
	}
	if _, err := alice.TrashAgents(ctx, []string{"agt_b"}); err != nil {
		t.Fatalf("alice trash agt_b: %v", err)
	}
	emptyBob, err := bob.EmptyTrash(ctx, "bob")
	if err != nil || len(emptyBob) != 1 || emptyBob[0] != "agt_a" {
		t.Fatalf("bob EmptyTrash = %#v, %v", emptyBob, err)
	}
	if got := countRows(t, `SELECT count(*) FROM agents WHERE id = 'agt_b' AND is_deleted = true`); got != 1 {
		t.Fatalf("agt_b should remain trashed, count=%d", got)
	}
	emptyOwner, err := alice.EmptyTrash(ctx, "")
	if err != nil || len(emptyOwner) != 1 || emptyOwner[0] != "agt_b" {
		t.Fatalf("owner EmptyTrash = %#v, %v", emptyOwner, err)
	}

	if _, err := alice.TrashAgents(ctx, []string{"agt_p"}); err != nil {
		t.Fatalf("trash agt_p: %v", err)
	}
	if _, err := alice.PurgeAgents(ctx, []string{"agt_p", "agt_c"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("batch purge with live agent err = %v", err)
	}
	if got := countRows(t, `SELECT count(*) FROM agents WHERE id = 'agt_p' AND is_deleted = true`); got != 1 {
		t.Fatalf("failed batch purge removed agent, count=%d", got)
	}
	if _, err := alice.PurgeAgents(ctx, []string{"agt_p"}); err != nil {
		t.Fatalf("purge agt_p: %v", err)
	}
	if got := countRows(t, `SELECT count(*) FROM agents WHERE id = 'agt_p'`); got != 0 {
		t.Fatalf("agt_p remains = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM sessions WHERE id = 'sess_p'`); got != 0 {
		t.Fatalf("empty session shell remains = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM topics WHERE id = 'top_p'`); got != 0 {
		t.Fatalf("owned topic remains = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM messages WHERE id = 'msg_p_loose'`); got != 0 {
		t.Fatalf("topicless message remains = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM topics WHERE id = 'top_survive'`); got != 1 {
		t.Fatalf("surviving topic deleted = %d", got)
	}
	if got := nullableScalarString(t, `SELECT agent_id FROM messages WHERE id = 'msg_survive'`); got != nil {
		t.Fatalf("surviving message agent_id = %q", *got)
	}
	if got := nullableScalarString(t, `SELECT agent_id FROM threads WHERE id = 'th_survive'`); got != nil {
		t.Fatalf("surviving thread agent_id = %q", *got)
	}
	if got := countRows(t, `SELECT count(*) FROM resource_permissions WHERE resource_type = 'agent' AND resource_id = 'agt_p'`); got != 0 {
		t.Fatalf("resource permissions remain = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM trash_items WHERE workspace_id = $1`, wsOne); got != 0 {
		t.Fatalf("workspace trash items remain = %d", got)
	}
}

func TestAgentStoreAgencyConfigSanitization(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "member")
	insertDeviceRow(t, "bob", "dev_public", wsOne, "public")
	insertDeviceRow(t, "bob", "dev_bob_private", wsOne, "private")
	insertDeviceRow(t, "alice", "dev_alice_private", wsOne, "private")
	clock := time.Date(2026, 12, 20, 13, 30, 0, 0, time.UTC)
	alice := newWorkspaceAgentStore("alice", wsOne, &clock)

	value, err := alice.SanitizeAgencyConfig(context.Background(), map[string]any{
		"boundDeviceId":                  "dev_bob_private",
		"executionTarget":                "device",
		"executionTargetSelectionPolicy": "fixed",
		"workingDirByDevice": map[string]any{
			"dev_public":        "/public",
			"dev_bob_private":   "/bob",
			"dev_alice_private": "/alice",
		},
	})
	if err != nil {
		t.Fatalf("SanitizeAgencyConfig: %v", err)
	}
	config := value.(map[string]any)
	if _, exists := config["boundDeviceId"]; exists {
		t.Fatalf("foreign private boundDeviceId survived: %#v", config)
	}
	if config["executionTargetSelectionPolicy"] != "member" {
		t.Fatalf("fixed device policy was not downgraded: %#v", config)
	}
	working := config["workingDirByDevice"].(map[string]any)
	if len(working) != 2 || working["dev_public"] != "/public" ||
		working["dev_alice_private"] != "/alice" || working["dev_bob_private"] != nil {
		t.Fatalf("workingDirByDevice = %#v", working)
	}
}
