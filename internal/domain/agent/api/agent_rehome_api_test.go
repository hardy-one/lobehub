package api_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/api"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
)

type apiObjectDeleter struct {
	urls []string
	err  error
}

func (d *apiObjectDeleter) DeleteFileObject(_ context.Context, storedURL string) error {
	d.urls = append(d.urls, storedURL)
	return d.err
}

func (d *apiObjectDeleter) has(url string) bool {
	for _, value := range d.urls {
		if value == url {
			return true
		}
	}
	return false
}

func TestAgentHandlerTrashDeletedByGuard(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "erin"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "member")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "erin", "admin")
	ctx := testContext(t)
	alice := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsOne))
	bob := startAgentServer(t, pgtest.DB, testActor(t, "bob", wsOne))
	erin := startAgentServer(t, pgtest.DB, testActor(t, "erin", wsOne))

	createPublic := func(server agentTestServer, title string) string {
		t.Helper()
		resp, err := server.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
			Title:      strPtr(title),
			Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
		}))
		if err != nil {
			t.Fatalf("CreateAgent %s: %v", title, err)
		}
		return resp.Msg.GetAgent().GetId()
	}

	// An admin deletes the creator's public agent: the creator (a member) is
	// no longer allowed to restore or purge someone else's deletion.
	adminDeleted := createPublic(alice, "Admin Deleted")
	if _, err := erin.client.DeleteAgent(ctx, connect.NewRequest(&agentv1.DeleteAgentRequest{
		AgentId: adminDeleted,
	})); err != nil {
		t.Fatalf("admin DeleteAgent: %v", err)
	}
	_, err := alice.client.RestoreAgent(ctx, connect.NewRequest(&agentv1.RestoreAgentRequest{
		AgentId: adminDeleted,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = bob.client.RestoreAgent(ctx, connect.NewRequest(&agentv1.RestoreAgentRequest{
		AgentId: adminDeleted,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	if _, err := erin.client.RestoreAgent(ctx, connect.NewRequest(&agentv1.RestoreAgentRequest{
		AgentId: adminDeleted,
	})); err != nil {
		t.Fatalf("admin RestoreAgent: %v", err)
	}
	if _, err := erin.client.DeleteAgent(ctx, connect.NewRequest(&agentv1.DeleteAgentRequest{
		AgentId: adminDeleted,
	})); err != nil {
		t.Fatalf("admin re-delete: %v", err)
	}
	_, err = alice.client.PurgeAgent(ctx, connect.NewRequest(&agentv1.PurgeAgentRequest{
		AgentId: adminDeleted,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	if _, err := erin.client.PurgeAgent(ctx, connect.NewRequest(&agentv1.PurgeAgentRequest{
		AgentId: adminDeleted,
	})); err != nil {
		t.Fatalf("admin PurgeAgent: %v", err)
	}

	// The member who deleted their own agent manages it: restore then purge.
	bobDeleted := createPublic(bob, "Bob Deleted")
	if _, err := bob.client.DeleteAgent(ctx, connect.NewRequest(&agentv1.DeleteAgentRequest{
		AgentId: bobDeleted,
	})); err != nil {
		t.Fatalf("bob DeleteAgent: %v", err)
	}
	if _, err := bob.client.RestoreAgent(ctx, connect.NewRequest(&agentv1.RestoreAgentRequest{
		AgentId: bobDeleted,
	})); err != nil {
		t.Fatalf("bob RestoreAgent own deletion: %v", err)
	}
	if _, err := bob.client.DeleteAgent(ctx, connect.NewRequest(&agentv1.DeleteAgentRequest{
		AgentId: bobDeleted,
	})); err != nil {
		t.Fatalf("bob re-delete: %v", err)
	}
	if _, err := bob.client.PurgeAgent(ctx, connect.NewRequest(&agentv1.PurgeAgentRequest{
		AgentId: bobDeleted,
	})); err != nil {
		t.Fatalf("bob PurgeAgent own deletion: %v", err)
	}

	// Creator deletes own agent; another member cannot restore, owner/admin can.
	creatorDeleted := createPublic(alice, "Creator Deleted")
	if _, err := alice.client.DeleteAgent(ctx, connect.NewRequest(&agentv1.DeleteAgentRequest{
		AgentId: creatorDeleted,
	})); err != nil {
		t.Fatalf("alice DeleteAgent: %v", err)
	}
	_, err = bob.client.RestoreAgent(ctx, connect.NewRequest(&agentv1.RestoreAgentRequest{
		AgentId: creatorDeleted,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	if _, err := erin.client.RestoreAgent(ctx, connect.NewRequest(&agentv1.RestoreAgentRequest{
		AgentId: creatorDeleted,
	})); err != nil {
		t.Fatalf("admin RestoreAgent member deletion: %v", err)
	}

	// Empty trash: a member empties only their own deletions; the manager
	// clears the public root deleted by someone else.
	emptyBobSelf := createPublic(bob, "Bob Empty")
	emptyAlice := createPublic(alice, "Alice Empty")
	if _, err := bob.client.DeleteAgent(ctx, connect.NewRequest(&agentv1.DeleteAgentRequest{
		AgentId: emptyBobSelf,
	})); err != nil {
		t.Fatalf("bob delete empty: %v", err)
	}
	if _, err := erin.client.DeleteAgent(ctx, connect.NewRequest(&agentv1.DeleteAgentRequest{
		AgentId: emptyAlice,
	})); err != nil {
		t.Fatalf("admin delete empty: %v", err)
	}
	bobEmpty, err := bob.client.EmptyAgentTrash(ctx, connect.NewRequest(&agentv1.EmptyAgentTrashRequest{}))
	if err != nil || len(bobEmpty.Msg.GetAgentIds()) != 1 || bobEmpty.Msg.GetAgentIds()[0] != emptyBobSelf {
		t.Fatalf("bob EmptyAgentTrash = %v, %v", bobEmpty.Msg, err)
	}
	if got := countRows(t, `SELECT count(*) FROM agents WHERE id = $1 AND is_deleted = true`, emptyAlice); got != 1 {
		t.Fatalf("manager deletion emptied by member = %d", got)
	}
	erinEmpty, err := erin.client.EmptyAgentTrash(ctx, connect.NewRequest(&agentv1.EmptyAgentTrashRequest{}))
	if err != nil || len(erinEmpty.Msg.GetAgentIds()) != 1 || erinEmpty.Msg.GetAgentIds()[0] != emptyAlice {
		t.Fatalf("admin EmptyAgentTrash = %v, %v", erinEmpty.Msg, err)
	}

	// NotFound on unknown ids (and after purge).
	_, err = alice.client.RestoreAgent(ctx, connect.NewRequest(&agentv1.RestoreAgentRequest{AgentId: "agt_missing"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.client.PurgeAgent(ctx, connect.NewRequest(&agentv1.PurgeAgentRequest{AgentId: "agt_missing"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = erin.client.PurgeAgent(ctx, connect.NewRequest(&agentv1.PurgeAgentRequest{AgentId: adminDeleted}))
	requireCode(t, err, connect.CodeNotFound)
}

func TestAgentHandlerTransferHandoverAndPurgeCrossDomainEffects(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	execSQL(t, `UPDATE workspaces SET primary_owner_id = 'alice' WHERE id = $1`, wsOne)
	clock := time.Date(2026, 12, 20, 18, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clock })}
	ctx := testContext(t)
	alice := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	bob := startAgentServer(t, pgtest.DB, testActor(t, "bob", wsOne), opts...)

	// Cross-scope transfer through the RPC moves cross-domain dependencies.
	created, err := alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Title: strPtr("Move Me"), Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
	}))
	if err != nil {
		t.Fatalf("create move agent: %v", err)
	}
	moveID := created.Msg.GetAgent().GetId()
	execSQL(t, `INSERT INTO user_connectors
		(id, user_id, identifier, name, source_type, status, workspace_id, agent_id)
		VALUES ('88888888-8888-8888-8888-888888888888', 'alice', 'mv', 'move connector',
		        'mcp', 'connected', $1, $2)`, wsOne, moveID)
	execSQL(t, `INSERT INTO knowledge_bases (id, name, user_id, workspace_id, type, settings)
		VALUES ('kb_move_api', 'Move Space', 'alice', $1, 'agent',
		        jsonb_build_object('owner', jsonb_build_object('id', $2::text)))`,
		wsOne, moveID)
	execSQL(t, `INSERT INTO agent_provider_accounts
		(id, user_id, workspace_id, provider, visibility)
		VALUES ('99999999-9999-9999-9999-999999999999', 'alice', $1, 'openai', 'public')`, wsOne)
	execSQL(t, `INSERT INTO agent_account_bindings (agent_id, account_id, user_id, workspace_id)
		VALUES ($1, '99999999-9999-9999-9999-999999999999', 'alice', $2)`, moveID, wsOne)
	if _, err := alice.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: moveID,
	})); err != nil {
		t.Fatalf("TransferAgent to personal: %v", err)
	}
	if got := queryString(t, `SELECT coalesce(workspace_id, 'personal') || '|' || user_id
		FROM user_connectors WHERE id = '88888888-8888-8888-8888-888888888888'`); got != "personal|alice" {
		t.Fatalf("connector after cross-scope transfer = %q", got)
	}
	if got := queryString(t, `SELECT coalesce(workspace_id, 'personal') FROM knowledge_bases WHERE id = 'kb_move_api'`); got != "personal" {
		t.Fatalf("agent space after cross-scope transfer = %q", got)
	}
	if got := queryString(t, `SELECT coalesce(workspace_id, 'personal') FROM agent_account_bindings
		WHERE agent_id = $1`, moveID); got != "personal" {
		t.Fatalf("quota binding after cross-scope transfer = %q", got)
	}
	if got := queryString(t, `SELECT coalesce(workspace_id, 'personal') FROM agent_provider_accounts
		WHERE id = '99999999-9999-9999-9999-999999999999'`); got != "personal" {
		t.Fatalf("exclusive provider account after cross-scope transfer = %q", got)
	}

	// Same-workspace handover rehomes quota, labels, space, connectors, and
	// documents.
	hand, err := alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Title: strPtr("Handover"), Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
	}))
	if err != nil {
		t.Fatalf("create handover agent: %v", err)
	}
	handID := hand.Msg.GetAgent().GetId()
	execSQL(t, `INSERT INTO user_connectors
		(id, user_id, identifier, name, source_type, status, workspace_id, agent_id)
		VALUES ('aaaaaaaa-1111-1111-1111-aaaaaaaaaaaa', 'alice', 'hand', 'hand connector',
		        'mcp', 'connected', $1, $2)`, wsOne, handID)
	execSQL(t, `INSERT INTO agent_labels (id, name, user_id, workspace_id)
		VALUES ('bbbbbbbb-1111-1111-1111-bbbbbbbbbbbb', 'Hand Label', 'alice', $1)`, wsOne)
	execSQL(t, `INSERT INTO agent_label_assignments (label_id, agent_id, user_id, workspace_id)
		VALUES ('bbbbbbbb-1111-1111-1111-bbbbbbbbbbbb', $1, 'alice', $2)`, handID, wsOne)
	execSQL(t, `INSERT INTO documents
		(id, file_type, total_char_count, total_line_count, source_type, source, user_id, workspace_id, visibility)
		VALUES ('doc_hand_api', 'markdown', 1, 1, 'agent', 'agent-document://`+handID+`/x.md',
		        'alice', $1, 'public')`, wsOne)
	execSQL(t, `INSERT INTO agent_documents (agent_id, document_id, user_id, workspace_id)
		VALUES ($1, 'doc_hand_api', 'alice', $2)`, handID, wsOne)

	pending, err := alice.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: handID, TargetMemberId: strPtr("bob"),
	}))
	if err != nil {
		t.Fatalf("initiate handover: %v", err)
	}
	if _, err := bob.client.TransferAgentOwnership(ctx, connect.NewRequest(&agentv1.TransferAgentOwnershipRequest{
		RequestId: pending.Msg.GetRequestId(),
	})); err != nil {
		t.Fatalf("accept handover: %v", err)
	}
	if got := queryString(t, `SELECT user_id FROM user_connectors WHERE id = 'aaaaaaaa-1111-1111-1111-aaaaaaaaaaaa'`); got != "bob" {
		t.Fatalf("handover connector owner = %q", got)
	}
	if got := queryString(t, `SELECT user_id FROM agent_label_assignments WHERE agent_id = $1`, handID); got != "bob" {
		t.Fatalf("handover label assignment owner = %q", got)
	}
	if got := queryString(t, `SELECT user_id FROM documents WHERE id = 'doc_hand_api'`); got != "bob" {
		t.Fatalf("handover dedicated document owner = %q", got)
	}

	// Purge through the API with an object deleter: released files reach the
	// port; a failing deleter rolls back and maps to FailedPrecondition.
	purgeClock := func() time.Time { return clock }
	okDeleter := &apiObjectDeleter{}
	alicePurge := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsOne),
		api.WithClock(purgeClock), api.WithObjectDeleter(okDeleter))
	purgeAgent, err := alicePurge.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Title: strPtr("Purge API"), Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
	}))
	if err != nil {
		t.Fatalf("create purge agent: %v", err)
	}
	purgeID := purgeAgent.Msg.GetAgent().GetId()
	execSQL(t, `INSERT INTO global_files (hash_id, file_type, size, url)
		VALUES ('hash_api_doc', 'text/plain', 1, 'https://s3/api-doc')`)
	execSQL(t, `INSERT INTO files
		(id, user_id, file_type, name, size, url, workspace_id, file_hash, source)
		VALUES ('file_api_doc', 'alice', 'text/plain', 'doc', 1, 'https://s3/api-doc', $1,
		        'hash_api_doc', 'agent-document')`, wsOne)
	execSQL(t, `INSERT INTO documents
		(id, file_type, total_char_count, total_line_count, source_type, source, file_id, user_id, workspace_id)
		VALUES ('doc_api_purge', 'markdown', 1, 1, 'agent', 'agent-document://`+purgeID+`/p.md',
		        'file_api_doc', 'alice', $1)`, wsOne)
	execSQL(t, `INSERT INTO agent_documents (agent_id, document_id, user_id, workspace_id)
		VALUES ($1, 'doc_api_purge', 'alice', $2)`, purgeID, wsOne)
	execSQL(t, `INSERT INTO knowledge_bases (id, name, user_id, workspace_id, type, settings)
		VALUES ('kb_api_purge', 'Purge Space', 'alice', $1, 'agent',
		        jsonb_build_object('owner', jsonb_build_object('id', $2::text)))`, wsOne, purgeID)
	if _, err := alicePurge.client.DeleteAgent(ctx, connect.NewRequest(&agentv1.DeleteAgentRequest{
		AgentId: purgeID,
	})); err != nil {
		t.Fatalf("delete purge agent: %v", err)
	}
	if _, err := alicePurge.client.PurgeAgent(ctx, connect.NewRequest(&agentv1.PurgeAgentRequest{
		AgentId: purgeID,
	})); err != nil {
		t.Fatalf("purge agent: %v", err)
	}
	if !okDeleter.has("https://s3/api-doc") {
		t.Fatalf("object deleter urls = %v", okDeleter.urls)
	}
	if got := countRows(t, `SELECT count(*) FROM documents WHERE id = 'doc_api_purge'`); got != 0 {
		t.Fatalf("purged document remains = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM knowledge_bases WHERE id = 'kb_api_purge'`); got != 0 {
		t.Fatalf("purged agent space remains = %d", got)
	}

	failDeleter := &apiObjectDeleter{err: errors.New("storage unavailable")}
	aliceFail := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsOne),
		api.WithClock(purgeClock), api.WithObjectDeleter(failDeleter))
	failResp, err := aliceFail.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Title: strPtr("Purge Fail"), Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
	}))
	if err != nil {
		t.Fatalf("create fail purge agent: %v", err)
	}
	failID := failResp.Msg.GetAgent().GetId()
	execSQL(t, `INSERT INTO global_files (hash_id, file_type, size, url)
		VALUES ('hash_api_fail', 'text/plain', 1, 'https://s3/api-fail')`)
	execSQL(t, `INSERT INTO files
		(id, user_id, file_type, name, size, url, workspace_id, file_hash, source)
		VALUES ('file_api_fail', 'alice', 'text/plain', 'doc', 1, 'https://s3/api-fail', $1,
		        'hash_api_fail', 'agent-document')`, wsOne)
	execSQL(t, `INSERT INTO documents
		(id, file_type, total_char_count, total_line_count, source_type, source, file_id, user_id, workspace_id)
		VALUES ('doc_api_fail', 'markdown', 1, 1, 'agent', 'agent-document://`+failID+`/f.md',
		        'file_api_fail', 'alice', $1)`, wsOne)
	execSQL(t, `INSERT INTO agent_documents (agent_id, document_id, user_id, workspace_id)
		VALUES ($1, 'doc_api_fail', 'alice', $2)`, failID, wsOne)
	if _, err := aliceFail.client.DeleteAgent(ctx, connect.NewRequest(&agentv1.DeleteAgentRequest{
		AgentId: failID,
	})); err != nil {
		t.Fatalf("delete fail purge agent: %v", err)
	}
	_, err = aliceFail.client.PurgeAgent(ctx, connect.NewRequest(&agentv1.PurgeAgentRequest{
		AgentId: failID,
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	if got := countRows(t, `SELECT count(*) FROM agents WHERE id = $1 AND is_deleted = true`, failID); got != 1 {
		t.Fatalf("failed purge did not roll back agent = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM files WHERE id = 'file_api_fail'`); got != 1 {
		t.Fatalf("failed purge removed file row = %d", got)
	}
	if _, err := alicePurge.client.PurgeAgent(ctx, connect.NewRequest(&agentv1.PurgeAgentRequest{
		AgentId: failID,
	})); err != nil {
		t.Fatalf("retry purge with healthy deleter: %v", err)
	}
	if got := countRows(t, `SELECT count(*) FROM agents WHERE id = $1`, failID); got != 0 {
		t.Fatalf("retried purge left agent = %d", got)
	}
}
