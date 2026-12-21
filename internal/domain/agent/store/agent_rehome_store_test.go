package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

const (
	paExclusive = "11111111-1111-1111-1111-111111111111"
	paShared    = "22222222-2222-2222-2222-222222222222"
)

func insertKB(t *testing.T, id, userID string, workspaceID any, kbType string, settings string) {
	t.Helper()
	execSQL(t, `INSERT INTO knowledge_bases (id, name, user_id, workspace_id, type, settings, visibility)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb, 'public')`,
		id, "KB "+id, userID, workspaceID, kbType, settings)
}

func insertDocument(
	t *testing.T,
	id, userID string,
	workspaceID, fileID, kbID any,
	source, sourceType string,
	slug any,
) {
	t.Helper()
	execSQL(t, `INSERT INTO documents
		(id, title, content, file_type, filename, total_char_count, total_line_count,
		 source_type, source, file_id, user_id, workspace_id, knowledge_base_id, slug, visibility)
		VALUES ($1, $2, 'body', 'markdown', $2, 4, 1, $3, $4, $5, $6, $7, $8, $9, 'public')`,
		id, "Doc "+id, sourceType, source, fileID, userID, workspaceID, kbID, slug)
}

func insertFile(t *testing.T, id, userID string, workspaceID any, fileHash, source, url, metadataJSON string) {
	t.Helper()
	var hashArg any
	if fileHash != "" {
		hashArg = fileHash
	}
	execSQL(t, `INSERT INTO files
		(id, user_id, file_type, name, size, url, workspace_id, file_hash, source, metadata)
		VALUES ($1, $2, 'text/plain', $1, 10, $3, $4, $5, $6, $7::jsonb)`,
		id, userID, url, workspaceID, hashArg, source, metadataJSON)
}

func insertGlobalFile(t *testing.T, hash, url string) {
	t.Helper()
	execSQL(t, `INSERT INTO global_files (hash_id, file_type, size, url)
		VALUES ($1, 'text/plain', 10, $2)`, hash, url)
}

func insertExpertiseDomain(t *testing.T, id, userID string, workspaceID any, visibility string) {
	t.Helper()
	execSQL(t, `INSERT INTO expertise_domains (id, slug, title, user_id, workspace_id, visibility, domain_filter)
		VALUES ($1, $2, $3, $4, $5, $6, '{}')`,
		id, id, id, userID, workspaceID, visibility)
}

func insertExpertiseBinding(t *testing.T, domainID, agentID string, workspaceID any) {
	t.Helper()
	execSQL(t, `INSERT INTO expertise_bindings (domain_id, agent_id, workspace_id)
		VALUES ($1, $2, $3)`, domainID, agentID, workspaceID)
}

func insertConnector(t *testing.T, userID string, workspaceID, agentID, metadata any) string {
	t.Helper()
	var id string
	if err := pgtest.DB.QueryRowContext(context.Background(), `
		INSERT INTO user_connectors
			(user_id, identifier, name, source_type, status, is_enabled, workspace_id, agent_id, metadata)
		VALUES ($1, gen_random_uuid()::text, 'connector', 'mcp', 'connected', true, $2, $3, $4::jsonb)
		RETURNING id::text`, userID, workspaceID, agentID, metadata).Scan(&id); err != nil {
		t.Fatalf("insert connector: %v", err)
	}
	return id
}

func insertConnectorTool(t *testing.T, connectorID, userID string, workspaceID any) {
	t.Helper()
	execSQL(t, `INSERT INTO user_connector_tools
		(user_connector_id, user_id, tool_name, crud_type, permission, workspace_id)
		VALUES ($1::uuid, $2, 'tool', 'read', 'member', $3)`,
		connectorID, userID, workspaceID)
}

func TestAgentStoreTransferCrossDomainRehomeAndRollback(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	clock := time.Date(2026, 12, 20, 16, 0, 0, 0, time.UTC)
	ctx := context.Background()
	alicePersonal := newPersonalAgentStore("alice", &clock)

	if _, err := alicePersonal.Create(ctx, store.CreateAgentInput{
		ID: "agt_move", Slug: strPtr("move"), Title: strPtr("Move"), Visibility: "private",
	}); err != nil {
		t.Fatalf("create agt_move: %v", err)
	}
	if _, err := alicePersonal.Create(ctx, store.CreateAgentInput{
		ID: "agt_other", Slug: strPtr("other"), Title: strPtr("Other"), Visibility: "private",
	}); err != nil {
		t.Fatalf("create agt_other: %v", err)
	}

	// Labels: cross-scope transfer detaches the source label assignments.
	execSQL(t, `INSERT INTO agent_labels (id, name, user_id)
		VALUES ('33333333-3333-3333-3333-333333333333', 'Source', 'alice')`)
	execSQL(t, `INSERT INTO agent_label_assignments (label_id, agent_id, user_id)
		VALUES ('33333333-3333-3333-3333-333333333333', 'agt_move', 'alice')`)

	// Quota: bindings move; exclusive provider accounts follow the moving user.
	insertProviderAccount(t, paExclusive, "alice", nil, "openai", "public")
	insertProviderAccount(t, paShared, "alice", nil, "anthropic", "public")
	execSQL(t, `INSERT INTO agent_account_bindings (agent_id, account_id, user_id, workspace_id)
		VALUES ('agt_move', $1::uuid, 'alice', NULL),
		       ('agt_move', $2::uuid, 'alice', NULL),
		       ('agt_other', $2::uuid, 'alice', NULL)`,
		paExclusive, paShared)

	// Knowledge mounts move with the agent.
	insertKB(t, "kb_mount", "alice", nil, "custom", `{}`)
	execSQL(t, `INSERT INTO agents_knowledge_bases (agent_id, knowledge_base_id, user_id)
		VALUES ('agt_move', 'kb_mount', 'alice')`)
	insertFile(t, "file_mount", "alice", nil, "", "", "https://s3/mount", `{}`)
	execSQL(t, `INSERT INTO agents_files (file_id, agent_id, user_id)
		VALUES ('file_mount', 'agt_move', 'alice')`)

	// Connectors: ordinary agent-owned rows move (foreign ones stripped to
	// reauthorization shells), mounted base rows unmount, agentEval stays put.
	connOwn := insertConnector(t, "alice", nil, strPtr("agt_move"), `{}`)
	connForeign := insertConnector(t, "bob", nil, strPtr("agt_move"),
		`{"composio":{"connectedAccountId":"acct","linkedByUserId":"bob","redirectUrl":"https://r","status":"ACTIVE","appSlug":"github"}}`)
	execSQL(t, `UPDATE user_connectors SET credentials = 'secret', token_expires_at = now() WHERE id = $1::uuid`, connOwn)
	insertConnectorTool(t, connOwn, "alice", nil)
	insertConnectorTool(t, connForeign, "bob", nil)
	connMounted := insertConnector(t, "alice", nil, nil, `{"mountedByAgentId":"agt_move"}`)
	connEval := insertConnector(t, "bob", nil, strPtr("agt_move"), `{"agentEval":true}`)

	// Expertise: exclusive domains follow the agent; shared domains stay.
	insertExpertiseDomain(t, "dom_excl", "alice", nil, "private")
	insertExpertiseBinding(t, "dom_excl", "agt_move", nil)
	execSQL(t, `INSERT INTO expertise_insights (domain_id, user_id, kind, headline, body)
		VALUES ('dom_excl', 'alice', 'trend', 'h', 'b')`)
	execSQL(t, `INSERT INTO expertise_runs
		(domain_id, run_index, actor_type, actor_id, subject_type, subject_id, user_id)
		VALUES ('dom_excl', 1, 'agent', 'agt_move', 'topic', 't', 'alice')`)
	insertExpertiseDomain(t, "dom_shared", "alice", nil, "private")
	insertExpertiseBinding(t, "dom_shared", "agt_move", nil)
	insertExpertiseBinding(t, "dom_shared", "agt_other", nil)
	execSQL(t, `INSERT INTO expertise_insights (domain_id, user_id, kind, headline, body)
		VALUES ('dom_shared', 'alice', 'trend', 'h', 'b')`)

	// Spaces and documents.
	insertKB(t, "kb_agent", "alice", nil, "agent", `{"owner":{"id":"agt_move"}}`)
	insertGlobalFile(t, "hash_doc", "https://s3/doc")
	insertFile(t, "file_doc", "alice", nil, "hash_doc", "agent-document", "https://s3/doc", `{}`)
	insertDocument(t, "doc_dedicated", "alice", nil, "file_doc", "kb_agent",
		"agent-document://agt_move/a.md", "agent", "docslug")
	insertDocument(t, "doc_assoc", "alice", nil, nil, nil, "manual", "user", nil)
	insertDocument(t, "doc_ext", "alice", nil, nil, nil, "agent-document://agt_move/ext.md", "agent", nil)
	insertDocument(t, "doc_in_space", "alice", nil, nil, "kb_agent", "manual", "user", nil)
	insertDocument(t, "doc_target", "bob", wsOne, nil, nil, "manual", "user", "docslug")
	execSQL(t, `INSERT INTO agent_documents (agent_id, document_id, user_id)
		VALUES ('agt_move', 'doc_dedicated', 'alice'),
		       ('agt_move', 'doc_assoc', 'alice'),
		       ('agt_move', 'doc_ext', 'alice'),
		       ('agt_other', 'doc_ext', 'alice')`)
	execSQL(t, `INSERT INTO document_histories
		(id, document_id, user_id, editor_data, save_source, saved_at)
		VALUES ('dh_dedicated', 'doc_dedicated', 'alice', '{}', 'autosave', now())`)

	insertTopicRow(t, "top_move", "alice", "agt_move", nil, nil, nil, "Move topic")
	insertTopicRow(t, "top_stay", "alice", nil, nil, nil, nil, "Stay topic")
	execSQL(t, `INSERT INTO topic_documents (document_id, topic_id, user_id, workspace_id)
		VALUES ('doc_dedicated', 'top_move', 'alice', NULL),
		       ('doc_assoc', 'top_move', 'alice', NULL)`)
	execSQL(t, `INSERT INTO tasks
		(id, identifier, seq, created_by_user_id, created_by_agent_id, assignee_agent_id,
		 instruction, workspace_id)
		VALUES ('task_move', 'T-1', 1, 'alice', 'agt_move', 'agt_move', 'move', NULL)`)
	execSQL(t, `INSERT INTO task_documents (task_id, document_id, user_id, workspace_id, visibility)
		VALUES ('task_move', 'doc_dedicated', 'alice', NULL, 'public'),
		       ('task_move', 'doc_assoc', 'alice', NULL, 'public')`)

	results, err := alicePersonal.TransferAgents(ctx, store.TransferAgentsInput{
		AgentIDs:             []string{"agt_move"},
		TargetWorkspaceID:    strPtr(wsOne),
		TargetUserID:         "alice",
		TargetVisibility:     "public",
		RejectForeignContent: false,
	})
	if err != nil || len(results) != 1 || results[0].Agent.WorkspaceID == nil ||
		*results[0].Agent.WorkspaceID != wsOne {
		t.Fatalf("TransferAgents = %#v, %v", results, err)
	}

	// Labels detached.
	if got := countRows(t, `SELECT count(*) FROM agent_label_assignments WHERE agent_id = 'agt_move'`); got != 0 {
		t.Fatalf("label assignments after transfer = %d", got)
	}
	// Quota.
	if got := countRows(t, `SELECT count(*) FROM agent_account_bindings
		WHERE agent_id = 'agt_move' AND user_id = 'alice' AND workspace_id = $1`, wsOne); got != 2 {
		t.Fatalf("agent account bindings moved = %d", got)
	}
	if got := scalarString(t, `SELECT coalesce(workspace_id, '') FROM agent_provider_accounts WHERE id = $1::uuid`, paExclusive); got != wsOne {
		t.Fatalf("exclusive provider account workspace = %q", got)
	}
	if got := nullableScalarString(t, `SELECT workspace_id FROM agent_provider_accounts WHERE id = $1::uuid`, paShared); got != nil {
		t.Fatalf("shared provider account workspace = %v", got)
	}
	// Knowledge mounts.
	if got := scalarString(t, `SELECT coalesce(workspace_id, '') FROM agents_knowledge_bases WHERE agent_id = 'agt_move'`); got != wsOne {
		t.Fatalf("kb mount workspace = %q", got)
	}
	if got := scalarString(t, `SELECT coalesce(workspace_id, '') FROM agents_files WHERE agent_id = 'agt_move'`); got != wsOne {
		t.Fatalf("file mount workspace = %q", got)
	}
	// Connectors.
	if got := scalarString(t, `SELECT coalesce(workspace_id, '') || '|' || user_id || '|' || coalesce(credentials, 'missing')
		FROM user_connectors WHERE id = $1::uuid`, connOwn); got != wsOne+"|alice|secret" {
		t.Fatalf("own connector = %q", got)
	}
	if got := scalarString(t, `SELECT user_id || '|' || coalesce(credentials, 'null') || '|' ||
		status || '|' || is_enabled::text || '|' || coalesce(token_expires_at::text, 'null') || '|' ||
		coalesce(metadata -> 'composio' ->> 'status', '') || '|' ||
		coalesce(metadata -> 'composio' ->> 'appSlug', '') || '|' ||
		coalesce(metadata -> 'composio' ->> 'connectedAccountId', 'gone') || '|' ||
		coalesce(metadata -> 'composio' ->> 'linkedByUserId', 'gone') || '|' ||
		coalesce(metadata -> 'composio' ->> 'redirectUrl', 'gone')
		FROM user_connectors WHERE id = $1::uuid`, connForeign); got != "alice|null|disconnected|false|null|PENDING|github|gone|gone|gone" {
		t.Fatalf("foreign connector = %q", got)
	}
	if got := countRows(t, `SELECT count(*) FROM user_connector_tools
		WHERE user_connector_id IN ($1::uuid, $2::uuid) AND user_id = 'alice' AND workspace_id = $3`,
		connOwn, connForeign, wsOne); got != 2 {
		t.Fatalf("connector tools moved = %d", got)
	}
	if got := scalarString(t, `SELECT coalesce(metadata ->> 'mountedByAgentId', 'unmounted')
		FROM user_connectors WHERE id = $1::uuid`, connMounted); got != "unmounted" {
		t.Fatalf("mounted base connector = %q", got)
	}
	if got := scalarString(t, `SELECT coalesce(metadata ->> 'agentEval', '') || '|' || user_id
		FROM user_connectors WHERE id = $1::uuid`, connEval); got != "true|bob" {
		t.Fatalf("eval connector = %q", got)
	}
	// Expertise.
	if got := scalarString(t, `SELECT user_id || '|' || coalesce(workspace_id, '') FROM expertise_domains WHERE id = 'dom_excl'`); got != "alice|"+wsOne {
		t.Fatalf("exclusive expertise domain = %q", got)
	}
	if got := scalarString(t, `SELECT coalesce(workspace_id, '') FROM expertise_insights WHERE domain_id = 'dom_excl'`); got != wsOne {
		t.Fatalf("exclusive expertise insight = %q", got)
	}
	if got := scalarString(t, `SELECT coalesce(workspace_id, '') FROM expertise_runs WHERE domain_id = 'dom_excl'`); got != wsOne {
		t.Fatalf("exclusive expertise run = %q", got)
	}
	if got := nullableScalarString(t, `SELECT workspace_id FROM expertise_domains WHERE id = 'dom_shared'`); got != nil {
		t.Fatalf("shared expertise domain = %v", got)
	}
	if got := countRows(t, `SELECT count(*) FROM expertise_bindings
		WHERE agent_id = 'agt_move' AND workspace_id = $1`, wsOne); got != 2 {
		t.Fatalf("expertise bindings moved = %d", got)
	}
	// Documents: dedicated moved, associated/external detached, junctions split.
	if got := scalarString(t, `SELECT user_id || '|' || coalesce(workspace_id, '') || '|' || coalesce(slug, 'null') || '|' || coalesce(knowledge_base_id, 'null')
		FROM documents WHERE id = 'doc_dedicated'`); got != "alice|"+wsOne+"|null|kb_agent" {
		t.Fatalf("dedicated document = %q", got)
	}
	if got := scalarString(t, `SELECT coalesce(workspace_id, '') FROM document_histories WHERE id = 'dh_dedicated'`); got != wsOne {
		t.Fatalf("document history = %q", got)
	}
	if got := scalarString(t, `SELECT coalesce(workspace_id, '') FROM agent_documents WHERE agent_id = 'agt_move' AND document_id = 'doc_dedicated'`); got != wsOne {
		t.Fatalf("dedicated binding = %q", got)
	}
	if got := countRows(t, `SELECT count(*) FROM agent_documents WHERE agent_id = 'agt_move'`); got != 1 {
		t.Fatalf("remaining bindings for agt_move = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM documents WHERE id IN ('doc_assoc', 'doc_ext') AND workspace_id IS NULL`); got != 2 {
		t.Fatalf("associated documents moved = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM agent_documents WHERE agent_id = 'agt_other' AND document_id = 'doc_ext'`); got != 1 {
		t.Fatalf("other agent binding removed = %d", got)
	}
	if got := scalarString(t, `SELECT coalesce(workspace_id, '') FROM topic_documents WHERE topic_id = 'top_move'`); got != wsOne {
		t.Fatalf("moved topic document junction = %q", got)
	}
	if got := countRows(t, `SELECT count(*) FROM topic_documents WHERE topic_id = 'top_move' AND document_id = 'doc_assoc'`); got != 0 {
		t.Fatalf("detached topic document junction remains = %d", got)
	}
	if got := scalarString(t, `SELECT coalesce(workspace_id, '') FROM task_documents WHERE task_id = 'task_move'`); got != wsOne {
		t.Fatalf("moved task document junction = %q", got)
	}
	if got := countRows(t, `SELECT count(*) FROM task_documents WHERE task_id = 'task_move' AND document_id = 'doc_assoc'`); got != 0 {
		t.Fatalf("detached task document junction remains = %d", got)
	}
	// Spaces: space moves, unmoved docs detach from it.
	if got := scalarString(t, `SELECT user_id || '|' || coalesce(workspace_id, '') || '|' || visibility
		FROM knowledge_bases WHERE id = 'kb_agent'`); got != "alice|"+wsOne+"|public" {
		t.Fatalf("agent space = %q", got)
	}
	if got := nullableScalarString(t, `SELECT knowledge_base_id FROM documents WHERE id = 'doc_in_space'`); got != nil {
		t.Fatalf("unmoved document kept space: %v", got)
	}

	// Rollback: a failing cross-domain write rolls the whole transfer back,
	// and retrying after the fault clears succeeds.
	if _, err := alicePersonal.Create(ctx, store.CreateAgentInput{
		ID: "agt_rb", Slug: strPtr("rb"), Title: strPtr("Rollback"), Visibility: "private",
	}); err != nil {
		t.Fatalf("create agt_rb: %v", err)
	}
	insertExpertiseDomain(t, "dom_rb", "alice", nil, "private")
	insertExpertiseBinding(t, "dom_rb", "agt_rb", nil)
	execSQL(t, `INSERT INTO expertise_insights (domain_id, user_id, kind, headline, body)
		VALUES ('dom_rb', 'alice', 'trend', 'h', 'b')`)
	connRB := insertConnector(t, "alice", nil, strPtr("agt_rb"), `{}`)
	insertDocument(t, "doc_rb", "alice", nil, nil, nil, "agent-document://agt_rb/rb.md", "agent", nil)
	execSQL(t, `INSERT INTO agent_documents (agent_id, document_id, user_id)
		VALUES ('agt_rb', 'doc_rb', 'alice')`)
	execSQL(t, `INSERT INTO agent_label_assignments (label_id, agent_id, user_id)
		VALUES ('33333333-3333-3333-3333-333333333333', 'agt_rb', 'alice')`)
	execSQL(t, `CREATE OR REPLACE FUNCTION agent_rehome_fail() RETURNS trigger AS $$
		BEGIN RAISE EXCEPTION 'forced failure'; END; $$ LANGUAGE plpgsql`)
	execSQL(t, `CREATE TRIGGER agent_rehome_fail_trg BEFORE UPDATE ON expertise_insights
		FOR EACH ROW EXECUTE FUNCTION agent_rehome_fail()`)
	defer func() {
		execSQL(t, `DROP TRIGGER IF EXISTS agent_rehome_fail_trg ON expertise_insights`)
		execSQL(t, `DROP FUNCTION IF EXISTS agent_rehome_fail()`)
	}()
	if _, err := alicePersonal.TransferAgents(ctx, store.TransferAgentsInput{
		AgentIDs:          []string{"agt_rb"},
		TargetWorkspaceID: strPtr(wsOne),
		TargetUserID:      "alice",
	}); err == nil {
		t.Fatal("TransferAgents should fail while expertise update trigger raises")
	}
	if got := scalarString(t, `SELECT coalesce(workspace_id, 'moved') FROM agents WHERE id = 'agt_rb'`); got != "moved" {
		t.Fatalf("failed transfer left agent moved: %q", got)
	}
	if got := scalarString(t, `SELECT coalesce(workspace_id, 'moved') FROM user_connectors WHERE id = $1::uuid`, connRB); got != "moved" {
		t.Fatalf("failed transfer left connector moved: %q", got)
	}
	if got := scalarString(t, `SELECT coalesce(workspace_id, 'moved') FROM documents WHERE id = 'doc_rb'`); got != "moved" {
		t.Fatalf("failed transfer left document moved: %q", got)
	}
	if got := countRows(t, `SELECT count(*) FROM agent_documents WHERE agent_id = 'agt_rb'`); got != 1 {
		t.Fatalf("failed transfer dropped binding: %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM agent_label_assignments WHERE agent_id = 'agt_rb'`); got != 1 {
		t.Fatalf("failed transfer dropped label assignment: %d", got)
	}
	if got := scalarString(t, `SELECT coalesce(workspace_id, 'moved') FROM expertise_domains WHERE id = 'dom_rb'`); got != "moved" {
		t.Fatalf("failed transfer left expertise domain moved: %q", got)
	}
	execSQL(t, `DROP TRIGGER agent_rehome_fail_trg ON expertise_insights`)
	if _, err := alicePersonal.TransferAgents(ctx, store.TransferAgentsInput{
		AgentIDs:          []string{"agt_rb"},
		TargetWorkspaceID: strPtr(wsOne),
		TargetUserID:      "alice",
	}); err != nil {
		t.Fatalf("retry TransferAgents after fault cleared: %v", err)
	}
	if got := scalarString(t, `SELECT coalesce(workspace_id, '') FROM agents WHERE id = 'agt_rb'`); got != wsOne {
		t.Fatalf("retried agent workspace = %q", got)
	}
}

func TestAgentStoreOwnershipHandoverCrossDomainRehome(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "carol", "member")
	execSQL(t, `UPDATE workspaces SET primary_owner_id = 'alice' WHERE id = $1`, wsOne)
	clock := time.Date(2026, 12, 20, 17, 0, 0, 0, time.UTC)
	ctx := context.Background()
	aliceWS := newWorkspaceAgentStore("alice", wsOne, &clock)
	bobWS := newWorkspaceAgentStore("bob", wsOne, &clock)

	if _, err := aliceWS.Create(ctx, store.CreateAgentInput{
		ID: "agt_hand", Slug: strPtr("hand"), Title: strPtr("Handover"), Visibility: "public",
	}); err != nil {
		t.Fatalf("create agt_hand: %v", err)
	}
	if _, err := aliceWS.Create(ctx, store.CreateAgentInput{
		ID: "agt_alice_other", Slug: strPtr("alice-other"), Title: strPtr("Other"), Visibility: "public",
	}); err != nil {
		t.Fatalf("create agt_alice_other: %v", err)
	}

	// Quota: bindings rehome; exclusive account follows, shared stays.
	insertProviderAccount(t, paExclusive, "alice", strPtr(wsOne), "openai", "public")
	insertProviderAccount(t, paShared, "alice", strPtr(wsOne), "anthropic", "public")
	execSQL(t, `INSERT INTO agent_account_bindings (agent_id, account_id, user_id, workspace_id)
		VALUES ('agt_hand', $1::uuid, 'alice', $3),
		       ('agt_hand', $2::uuid, 'alice', $3),
		       ('agt_alice_other', $2::uuid, 'alice', $3)`,
		paExclusive, paShared, wsOne)

	// Labels: assignments rehome; exclusive backing label follows.
	execSQL(t, `INSERT INTO agent_labels (id, name, user_id, workspace_id)
		VALUES ('44444444-4444-4444-4444-444444444444', 'Exclusive', 'alice', $1),
		       ('55555555-5555-5555-5555-555555555555', 'Shared', 'alice', $1)`, wsOne)
	execSQL(t, `INSERT INTO agent_label_assignments (label_id, agent_id, user_id, workspace_id)
		VALUES ('44444444-4444-4444-4444-444444444444', 'agt_hand', 'alice', $1),
		       ('55555555-5555-5555-5555-555555555555', 'agt_hand', 'alice', $1),
		       ('55555555-5555-5555-5555-555555555555', 'agt_alice_other', 'alice', $1)`, wsOne)

	// Space and knowledge mounts.
	insertKB(t, "kb_agent_space", "alice", wsOne, "agent", `{"owner":{"id":"agt_hand"}}`)
	insertKB(t, "kb_public", "alice", wsOne, "custom", `{}`)
	insertKB(t, "kb_carol_private", "carol", wsOne, "custom", `{}`)
	execSQL(t, `UPDATE knowledge_bases SET visibility = 'private' WHERE id = 'kb_carol_private'`)
	execSQL(t, `INSERT INTO agents_knowledge_bases (agent_id, knowledge_base_id, user_id, workspace_id)
		VALUES ('agt_hand', 'kb_public', 'alice', $1),
		       ('agt_hand', 'kb_carol_private', 'alice', $1)`, wsOne)
	insertFile(t, "file_public", "alice", wsOne, "", "chat-attachment", "https://s3/pub", `{}`)
	insertFile(t, "file_carol", "carol", wsOne, "", "chat-attachment", "https://s3/carol", `{}`)
	execSQL(t, `UPDATE files SET visibility = 'private' WHERE id = 'file_carol'`)
	execSQL(t, `INSERT INTO agents_files (file_id, agent_id, user_id, workspace_id)
		VALUES ('file_public', 'agt_hand', 'alice', $1),
		       ('file_public', 'agt_hand', 'bob', $1),
		       ('file_carol', 'agt_hand', 'alice', $1)`, wsOne)

	// Connectors: agent-owned shell rehomes to the recipient, others unmount.
	connOwn := insertConnector(t, "alice", wsOne, strPtr("agt_hand"),
		`{"composio":{"connectedAccountId":"acct","linkedByUserId":"alice","redirectUrl":"https://r","status":"ACTIVE","appSlug":"slack"}}`)
	execSQL(t, `UPDATE user_connectors SET credentials = 'secret' WHERE id = $1::uuid`, connOwn)
	insertConnectorTool(t, connOwn, "alice", wsOne)
	connCarolMounted := insertConnector(t, "carol", wsOne, nil, `{"mountedByAgentId":"agt_hand"}`)

	// Expertise: exclusive private domain follows; shared unbinds.
	insertExpertiseDomain(t, "dom_hand_excl", "carol", wsOne, "private")
	insertExpertiseBinding(t, "dom_hand_excl", "agt_hand", wsOne)
	insertExpertiseDomain(t, "dom_hand_shared", "carol", wsOne, "private")
	insertExpertiseBinding(t, "dom_hand_shared", "agt_hand", wsOne)
	insertExpertiseBinding(t, "dom_hand_shared", "agt_alice_other", wsOne)

	// Documents: dedicated rehomes with history; associated accessible
	// rehomes its binding only; inaccessible private binding detaches.
	insertKB(t, "kb_source", "alice", wsOne, "custom", `{}`)
	execSQL(t, `UPDATE knowledge_bases SET visibility = 'public' WHERE id = 'kb_source'`)
	execSQL(t, `INSERT INTO documents
		(id, file_type, total_char_count, total_line_count, source_type, source, user_id, workspace_id, visibility)
		VALUES ('doc_hand_ded', 'markdown', 1, 1, 'agent', 'agent-document://agt_hand/x.md', 'alice', $1, 'public'),
		       ('doc_hand_assoc', 'markdown', 1, 1, 'manual', 'manual', 'alice', $1, 'public'),
		       ('doc_hand_carol', 'markdown', 1, 1, 'manual', 'manual', 'carol', $1, 'private')`, wsOne)
	execSQL(t, `INSERT INTO agent_documents (agent_id, document_id, user_id, workspace_id)
		VALUES ('agt_hand', 'doc_hand_ded', 'alice', $1),
		       ('agt_hand', 'doc_hand_ded', 'bob', $1),
		       ('agt_hand', 'doc_hand_assoc', 'alice', $1),
		       ('agt_hand', 'doc_hand_carol', 'alice', $1)`, wsOne)
	execSQL(t, `INSERT INTO document_histories
		(id, document_id, user_id, editor_data, save_source, saved_at, workspace_id)
		VALUES ('dh_hand_ded', 'doc_hand_ded', 'alice', '{}', 'autosave', now(), $1)`, wsOne)

	req, err := aliceWS.CreateOwnershipTransferRequest(ctx, store.OwnershipTransferInput{
		AgentID: "agt_hand", InitiatorID: "alice", RecipientID: "bob", PreviousOwnerID: "alice",
	})
	if err != nil {
		t.Fatalf("CreateOwnershipTransferRequest: %v", err)
	}
	result, err := bobWS.AcceptOwnershipTransfer(ctx, store.OwnershipTransferAcceptInput{
		RequestID: req.ID, RecipientID: "bob",
	})
	if err != nil || result.Agent.UserID != "bob" || result.Request.Status != "accepted" {
		t.Fatalf("AcceptOwnershipTransfer = %#v, %v", result, err)
	}

	// Quota.
	if got := countRows(t, `SELECT count(*) FROM agent_account_bindings
		WHERE agent_id = 'agt_hand' AND user_id = 'bob'`); got != 2 {
		t.Fatalf("handover quota bindings = %d", got)
	}
	if got := scalarString(t, `SELECT user_id FROM agent_provider_accounts WHERE id = $1::uuid`, paExclusive); got != "bob" {
		t.Fatalf("exclusive provider account owner = %q", got)
	}
	if got := scalarString(t, `SELECT user_id FROM agent_provider_accounts WHERE id = $1::uuid`, paShared); got != "alice" {
		t.Fatalf("shared provider account owner = %q", got)
	}
	// Labels.
	if got := countRows(t, `SELECT count(*) FROM agent_label_assignments
		WHERE agent_id = 'agt_hand' AND user_id = 'bob'`); got != 2 {
		t.Fatalf("handover label assignments = %d", got)
	}
	if got := scalarString(t, `SELECT user_id FROM agent_labels WHERE id = '44444444-4444-4444-4444-444444444444'`); got != "bob" {
		t.Fatalf("exclusive label owner = %q", got)
	}
	if got := scalarString(t, `SELECT user_id FROM agent_labels WHERE id = '55555555-5555-5555-5555-555555555555'`); got != "alice" {
		t.Fatalf("shared label owner = %q", got)
	}
	// Space and mounts.
	if got := scalarString(t, `SELECT user_id FROM knowledge_bases WHERE id = 'kb_agent_space'`); got != "bob" {
		t.Fatalf("agent space owner = %q", got)
	}
	if got := countRows(t, `SELECT count(*) FROM agents_knowledge_bases
		WHERE agent_id = 'agt_hand' AND knowledge_base_id = 'kb_public' AND user_id = 'bob'`); got != 1 {
		t.Fatalf("retained kb mount = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM agents_knowledge_bases
		WHERE agent_id = 'agt_hand' AND knowledge_base_id = 'kb_carol_private'`); got != 0 {
		t.Fatalf("inaccessible kb mount remains = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM agents_files WHERE agent_id = 'agt_hand'`); got != 1 {
		t.Fatalf("agents_files after merge/detach = %d", got)
	}
	if got := scalarString(t, `SELECT user_id FROM agents_files WHERE agent_id = 'agt_hand' AND file_id = 'file_public'`); got != "bob" {
		t.Fatalf("retained file mount owner = %q", got)
	}
	// Connectors.
	if got := scalarString(t, `SELECT user_id || '|' || coalesce(credentials, 'null') || '|' ||
		status || '|' || is_enabled::text || '|' || coalesce(metadata -> 'composio' ->> 'status', '') || '|' ||
		coalesce(metadata -> 'composio' ->> 'connectedAccountId', 'gone') || '|' ||
		coalesce(metadata -> 'composio' ->> 'appSlug', '')
		FROM user_connectors WHERE id = $1::uuid`, connOwn); got != "bob|null|disconnected|false|PENDING|gone|slack" {
		t.Fatalf("handover connector = %q", got)
	}
	if got := countRows(t, `SELECT count(*) FROM user_connector_tools
		WHERE user_connector_id = $1::uuid AND user_id = 'bob'`, connOwn); got != 1 {
		t.Fatalf("handover connector tool rows = %d", got)
	}
	if got := scalarString(t, `SELECT coalesce(metadata ->> 'mountedByAgentId', 'unmounted')
		FROM user_connectors WHERE id = $1::uuid`, connCarolMounted); got != "unmounted" {
		t.Fatalf("carol mounted connector = %q", got)
	}
	// Expertise.
	if got := scalarString(t, `SELECT user_id FROM expertise_domains WHERE id = 'dom_hand_excl'`); got != "bob" {
		t.Fatalf("exclusive handover domain owner = %q", got)
	}
	if got := countRows(t, `SELECT count(*) FROM expertise_bindings
		WHERE domain_id = 'dom_hand_shared' AND agent_id = 'agt_hand'`); got != 0 {
		t.Fatalf("shared handover domain binding remains = %d", got)
	}
	if got := scalarString(t, `SELECT user_id FROM expertise_domains WHERE id = 'dom_hand_shared'`); got != "carol" {
		t.Fatalf("shared handover domain owner = %q", got)
	}
	// Documents.
	if got := countRows(t, `SELECT count(*) FROM agent_documents WHERE agent_id = 'agt_hand'`); got != 2 {
		t.Fatalf("handover bindings remaining = %d", got)
	}
	if got := scalarString(t, `SELECT user_id FROM documents WHERE id = 'doc_hand_ded'`); got != "bob" {
		t.Fatalf("dedicated handover document owner = %q", got)
	}
	if got := scalarString(t, `SELECT user_id FROM document_histories WHERE id = 'dh_hand_ded'`); got != "bob" {
		t.Fatalf("dedicated handover history owner = %q", got)
	}
	if got := scalarString(t, `SELECT user_id FROM documents WHERE id = 'doc_hand_assoc'`); got != "alice" {
		t.Fatalf("associated handover document owner = %q", got)
	}
	if got := countRows(t, `SELECT count(*) FROM agent_documents WHERE agent_id = 'agt_hand' AND document_id = 'doc_hand_assoc' AND user_id = 'bob'`); got != 1 {
		t.Fatalf("associated binding not rehomed = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM agent_documents WHERE agent_id = 'agt_hand' AND document_id = 'doc_hand_carol'`); got != 0 {
		t.Fatalf("inaccessible document binding remains = %d", got)
	}
}

func TestAgentStoreOwnershipHandoverRollback(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	clock := time.Date(2026, 12, 20, 19, 0, 0, 0, time.UTC)
	ctx := context.Background()
	aliceWS := newWorkspaceAgentStore("alice", wsOne, &clock)
	bobWS := newWorkspaceAgentStore("bob", wsOne, &clock)

	if _, err := aliceWS.Create(ctx, store.CreateAgentInput{
		ID: "agt_rb_hand", Slug: strPtr("rb-hand"), Title: strPtr("Rollback Handover"), Visibility: "public",
	}); err != nil {
		t.Fatalf("create agent: %v", err)
	}
	conn := insertConnector(t, "alice", wsOne, strPtr("agt_rb_hand"), `{}`)
	execSQL(t, `INSERT INTO global_files (hash_id, file_type, size, url)
		VALUES ('hash_rb_hand', 'text/plain', 1, 'https://s3/rb-hand')`)
	insertFile(t, "file_rb_hand", "alice", wsOne, "hash_rb_hand", "agent-document", "https://s3/rb-hand", `{}`)
	insertDocument(t, "doc_rb_hand", "alice", wsOne, "file_rb_hand", nil,
		"agent-document://agt_rb_hand/x.md", "agent", nil)
	execSQL(t, `INSERT INTO agent_documents (agent_id, document_id, user_id, workspace_id)
		VALUES ('agt_rb_hand', 'doc_rb_hand', 'alice', $1)`, wsOne)
	execSQL(t, `INSERT INTO document_histories
		(id, document_id, user_id, editor_data, save_source, saved_at, workspace_id)
		VALUES ('dh_rb_hand', 'doc_rb_hand', 'alice', '{}', 'autosave', now(), $1)`, wsOne)

	req, err := aliceWS.CreateOwnershipTransferRequest(ctx, store.OwnershipTransferInput{
		AgentID: "agt_rb_hand", InitiatorID: "alice", RecipientID: "bob", PreviousOwnerID: "alice",
	})
	if err != nil {
		t.Fatalf("create request: %v", err)
	}
	execSQL(t, `CREATE OR REPLACE FUNCTION agent_handover_fail() RETURNS trigger AS $$
		BEGIN RAISE EXCEPTION 'forced handover failure'; END; $$ LANGUAGE plpgsql`)
	execSQL(t, `CREATE TRIGGER agent_handover_fail_trg BEFORE UPDATE ON document_histories
		FOR EACH ROW EXECUTE FUNCTION agent_handover_fail()`)
	defer func() {
		execSQL(t, `DROP TRIGGER IF EXISTS agent_handover_fail_trg ON document_histories`)
		execSQL(t, `DROP FUNCTION IF EXISTS agent_handover_fail()`)
	}()

	if _, err := bobWS.AcceptOwnershipTransfer(ctx, store.OwnershipTransferAcceptInput{
		RequestID: req.ID, RecipientID: "bob",
	}); err == nil {
		t.Fatal("AcceptOwnershipTransfer should fail while history trigger raises")
	}
	if got := scalarString(t, `SELECT user_id FROM agents WHERE id = 'agt_rb_hand'`); got != "alice" {
		t.Fatalf("failed handover moved agent owner to %q", got)
	}
	if got := scalarString(t, `SELECT user_id FROM user_connectors WHERE id = $1::uuid`, conn); got != "alice" {
		t.Fatalf("failed handover moved connector owner to %q", got)
	}
	if got := scalarString(t, `SELECT user_id FROM documents WHERE id = 'doc_rb_hand'`); got != "alice" {
		t.Fatalf("failed handover moved document owner to %q", got)
	}
	if got := scalarString(t, `SELECT status FROM resource_transfer_requests WHERE id = $1`, req.ID); got != "pending" {
		t.Fatalf("failed handover request status = %q", got)
	}
	execSQL(t, `DROP TRIGGER agent_handover_fail_trg ON document_histories`)
	if _, err := bobWS.AcceptOwnershipTransfer(ctx, store.OwnershipTransferAcceptInput{
		RequestID: req.ID, RecipientID: "bob",
	}); err != nil {
		t.Fatalf("retry handover after fault cleared: %v", err)
	}
	if got := scalarString(t, `SELECT user_id FROM agents WHERE id = 'agt_rb_hand'`); got != "bob" {
		t.Fatalf("retried handover agent owner = %q", got)
	}
	if got := scalarString(t, `SELECT user_id FROM document_histories WHERE id = 'dh_rb_hand'`); got != "bob" {
		t.Fatalf("retried handover history owner = %q", got)
	}
}
