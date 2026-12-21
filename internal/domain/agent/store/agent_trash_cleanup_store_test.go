package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

type recordingObjectDeleter struct {
	urls []string
	err  error
}

func (d *recordingObjectDeleter) DeleteFileObject(_ context.Context, storedURL string) error {
	d.urls = append(d.urls, storedURL)
	return d.err
}

func (d *recordingObjectDeleter) has(url string) bool {
	for _, value := range d.urls {
		if value == url {
			return true
		}
	}
	return false
}

func insertChunkRow(t *testing.T, id, userID string, workspaceID any) {
	t.Helper()
	execSQL(t, `INSERT INTO chunks (id, text, user_id, workspace_id)
		VALUES ($1::uuid, 'chunk', $2, $3)`, id, userID, workspaceID)
}

func insertFileChain(t *testing.T, fileID, chunkID, documentID, userID string, workspaceID any) {
	t.Helper()
	execSQL(t, `INSERT INTO file_chunks (file_id, chunk_id, user_id, workspace_id)
		VALUES ($1, $2::uuid, $3, $4)`, fileID, chunkID, userID, workspaceID)
	execSQL(t, `INSERT INTO document_chunks (document_id, chunk_id, user_id, workspace_id)
		VALUES ($1, $2::uuid, $3, $4)`, documentID, chunkID, userID, workspaceID)
	execSQL(t, `INSERT INTO embeddings (chunk_id, user_id, workspace_id)
		VALUES ($1::uuid, $2, $3)`, chunkID, userID, workspaceID)
}

func insertAgentShareRow(t *testing.T, agentID string) string {
	t.Helper()
	var id string
	if err := pgtest.DB.QueryRowContext(context.Background(), `
		INSERT INTO agent_shares (agent_id, visibility) VALUES ($1, 'link')
		RETURNING id::text`, agentID).Scan(&id); err != nil {
		t.Fatalf("insert agent share: %v", err)
	}
	return id
}

func TestAgentStoreTrashPurgeExternalCleanupAndRollback(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	clock := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	ctx := context.Background()
	aliceWS := newWorkspaceAgentStore("alice", wsOne, &clock)
	bobWS := newWorkspaceAgentStore("bob", wsOne, &clock)

	if _, err := aliceWS.Create(ctx, store.CreateAgentInput{
		ID: "agt_purge", Slug: strPtr("purge"), Title: strPtr("Purge"), Visibility: "public",
	}); err != nil {
		t.Fatalf("create agt_purge: %v", err)
	}
	if _, err := bobWS.Create(ctx, store.CreateAgentInput{
		ID: "agt_keep", Slug: strPtr("keep"), Title: strPtr("Keep"), Visibility: "public",
	}); err != nil {
		t.Fatalf("create agt_keep: %v", err)
	}

	// Owned worktree metadata on a topic of the purged agent.
	execSQL(t, `INSERT INTO topics (id, user_id, workspace_id, agent_id, title, visibility, metadata)
		VALUES ('top_p', 'alice', $1, 'agt_purge', 'Purge topic', 'public',
		        '{"ownedWorktrees":[{"createdAt":"2026-12-01T00:00:00.000Z","path":"/tmp/wt","sourcePath":"/repo"}]}'::jsonb)`, wsOne)
	insertMessageRow(t, "msg_p", "assistant", "hello", "alice", "agt_purge", "top_p", nil, wsOne)

	// Files: tool-result image, dedicated agent document upload, share upload
	// and a shared document upload that must survive.
	insertGlobalFile(t, "hash_tool", "https://s3/tool")
	insertGlobalFile(t, "hash_doc", "https://s3/doc")
	insertFile(t, "file_tool", "alice", wsOne, "hash_tool", "tool-result", "https://s3/tool", `{}`)
	insertFile(t, "file_doc", "alice", wsOne, "hash_doc", "agent-document", "https://s3/doc", `{}`)
	insertFile(t, "file_shared_doc", "alice", wsOne, "", "agent-document", "https://s3/shared-doc", `{}`)
	insertChunkRow(t, "66666666-6666-6666-6666-666666666666", "alice", wsOne)
	execSQL(t, `INSERT INTO message_plugins (id, user_id, workspace_id, state)
		VALUES ('msg_p', 'alice', $1, '{"images":[{"fileId":"file_tool"}]}'::jsonb)`, wsOne)

	insertKB(t, "kb_agent_space", "alice", wsOne, "agent", `{"owner":{"id":"agt_purge"}}`)
	insertDocument(t, "doc_dedicated", "alice", wsOne, "file_doc", "kb_agent_space",
		"agent-document://agt_purge/guide.md", "agent", nil)
	insertDocument(t, "doc_shared", "alice", wsOne, "file_shared_doc", nil,
		"agent-document://agt_purge/shared.md", "agent", nil)
	insertDocument(t, "doc_space_other", "bob", wsOne, nil, "kb_agent_space",
		"manual", "user", nil)
	execSQL(t, `INSERT INTO agent_documents (agent_id, document_id, user_id, workspace_id)
		VALUES ('agt_purge', 'doc_dedicated', 'alice', $1),
		       ('agt_purge', 'doc_shared', 'alice', $1),
		       ('agt_keep', 'doc_shared', 'bob', $1)`, wsOne)
	insertFileChain(t, "file_doc", "66666666-6666-6666-6666-666666666666",
		"doc_dedicated", "alice", wsOne)

	shareID := insertAgentShareRow(t, "agt_purge")
	execSQL(t, `INSERT INTO agent_share_grants (share_id, user_id, source)
		VALUES ($1::uuid, 'bob', '{}'::jsonb)`, shareID)
	insertFile(t, "file_share", "alice", wsOne, "", "chat-attachment", "https://s3/share",
		`{"agentShare":{"shareId":"`+shareID+`","visitorUserId":"visitor"}}`)

	// Connectors: agent-owned cascades; a mounted base row unmounts.
	connAgent := insertConnector(t, "alice", wsOne, strPtr("agt_purge"), `{}`)
	connBase := insertConnector(t, "alice", wsOne, nil, `{"mountedByAgentId":"agt_purge"}`)

	// Inbound webhook is removed on trash.
	execSQL(t, `INSERT INTO inbound_webhooks
		(id, user_id, workspace_id, kind, agent_id, verification, config)
		VALUES ('77777777-7777-7777-7777-777777777777', 'alice', $1, 'generic', 'agt_purge', '{}', '{}')`, wsOne)

	// Trash records the pending worktree cleanup and removes live webhooks.
	trashed, err := aliceWS.TrashAgents(ctx, []string{"agt_purge"})
	if err != nil || len(trashed) != 1 {
		t.Fatalf("TrashAgents = %#v, %v", trashed, err)
	}
	if got := countRows(t, `SELECT count(*) FROM inbound_webhooks WHERE agent_id = 'agt_purge'`); got != 0 {
		t.Fatalf("inbound webhook survived trash = %d", got)
	}
	if got := scalarString(t, `SELECT metadata -> 'ownedWorktrees' -> 0 -> 'cleanup' ->> 'state' ||
		'|' || (metadata -> 'ownedWorktrees' -> 0 -> 'cleanup' ->> 'trigger') ||
		'|' || (metadata -> 'ownedWorktrees' -> 0 -> 'cleanup' ->> 'at')
		FROM topics WHERE id = 'top_p'`); got != "pending|trashed|2026-12-20T12:00:00.000Z" {
		t.Fatalf("worktree cleanup record = %q", got)
	}
	rootID := scalarString(t, `SELECT id::text FROM trash_items
		WHERE resource_type = 'agent' AND resource_id = 'agt_purge'`)
	deletedBy, err := aliceWS.TrashRootDeletedBy(ctx, []string{"agt_purge"})
	if err != nil || deletedBy["agt_purge"] != "alice" {
		t.Fatalf("TrashRootDeletedBy = %#v, %v", deletedBy, err)
	}
	roots, err := aliceWS.ListTrashRoots(ctx, "agent")
	if err != nil || len(roots) != 1 || roots[0].ResourceID != "agt_purge" {
		t.Fatalf("ListTrashRoots = %#v, %v", roots, err)
	}

	// Restoring the agent cancels the trash-triggered cleanup record; trashing
	// again re-arms it.
	if _, err := aliceWS.RestoreAgents(ctx, []string{"agt_purge"}); err != nil {
		t.Fatalf("RestoreAgents: %v", err)
	}
	if got := scalarString(t, `SELECT coalesce(metadata -> 'ownedWorktrees' -> 0 -> 'cleanup' ->> 'state', 'cleared')
		FROM topics WHERE id = 'top_p'`); got != "cleared" {
		t.Fatalf("restored worktree cleanup = %q", got)
	}
	if _, err := aliceWS.TrashAgents(ctx, []string{"agt_purge"}); err != nil {
		t.Fatalf("re-trash agt_purge: %v", err)
	}
	if got := scalarString(t, `SELECT metadata -> 'ownedWorktrees' -> 0 -> 'cleanup' ->> 'state'
		FROM topics WHERE id = 'top_p'`); got != "pending" {
		t.Fatalf("re-trashed worktree cleanup = %q", got)
	}

	// A cleanup still waiting on its device blocks the purge.
	if _, err := aliceWS.PurgeAgents(ctx, []string{"agt_purge"}); !errors.Is(err, store.ErrAgentWorktreeCleanupPending) {
		t.Fatalf("purge with pending worktree cleanup err = %v", err)
	}
	if got := countRows(t, `SELECT count(*) FROM agents WHERE id = 'agt_purge'`); got != 1 {
		t.Fatalf("blocked purge removed agent = %d", got)
	}

	// Age the cleanup past the 30-day hold, then fail object deletion: the
	// whole purge rolls back and stays retryable.
	execSQL(t, `UPDATE topics SET metadata = jsonb_set(
		metadata, '{ownedWorktrees,0,cleanup,at}', to_jsonb('2026-11-01T00:00:00.000Z'::text))
		WHERE id = 'top_p'`)
	failing := &recordingObjectDeleter{err: errors.New("s3 down")}
	failingStore := store.NewAgentStore(pgtest.DB, store.AgentStoreOptions{
		UserID:        "alice",
		WorkspaceID:   strPtr(wsOne),
		Clock:         func() time.Time { return clock },
		ObjectDeleter: failing,
	})
	if _, err := failingStore.PurgeAgents(ctx, []string{"agt_purge"}); !errors.Is(err, store.ErrAgentFileObjectCleanup) {
		t.Fatalf("purge with failing object deleter err = %v", err)
	}
	if len(failing.urls) == 0 {
		t.Fatal("object deleter was not called")
	}
	for _, check := range []struct {
		name  string
		query string
		args  []any
		want  int
	}{
		{"agent rolled back", `SELECT count(*) FROM agents WHERE id = 'agt_purge'`, nil, 1},
		{"document rolled back", `SELECT count(*) FROM documents WHERE id = 'doc_dedicated'`, nil, 1},
		{"document binding rolled back", `SELECT count(*) FROM agent_documents WHERE agent_id = 'agt_purge' AND document_id = 'doc_dedicated'`, nil, 1},
		{"file rolled back", `SELECT count(*) FROM files WHERE id IN ('file_doc', 'file_tool', 'file_share')`, nil, 3},
		{"share rolled back", `SELECT count(*) FROM agent_shares WHERE agent_id = 'agt_purge'`, nil, 1},
		{"space rolled back", `SELECT count(*) FROM knowledge_bases WHERE id = 'kb_agent_space'`, nil, 1},
		{"connector rolled back", `SELECT count(*) FROM user_connectors WHERE id = $1::uuid`, []any{connAgent}, 1},
		{"trash registry rolled back", `SELECT count(*) FROM trash_items WHERE resource_type = 'agent' AND resource_id = 'agt_purge'`, nil, 1},
	} {
		if got := countRows(t, check.query, check.args...); got != check.want {
			t.Fatalf("%s: count = %d, want %d", check.name, got, check.want)
		}
	}
	if got := scalarString(t, `SELECT metadata ->> 'mountedByAgentId' FROM user_connectors WHERE id = $1::uuid`, connBase); got != "agt_purge" {
		t.Fatalf("mounted base connector changed on rollback: %q", got)
	}
	if got := scalarString(t, `SELECT knowledge_base_id FROM documents WHERE id = 'doc_space_other'`); got != "kb_agent_space" {
		t.Fatalf("space document changed on rollback: %q", got)
	}
	_ = rootID

	// Retry with a healthy deleter succeeds and releases every external side effect.
	healthy := &recordingObjectDeleter{}
	healthyStore := store.NewAgentStore(pgtest.DB, store.AgentStoreOptions{
		UserID:        "alice",
		WorkspaceID:   strPtr(wsOne),
		Clock:         func() time.Time { return clock },
		ObjectDeleter: healthy,
	})
	purged, err := healthyStore.PurgeAgents(ctx, []string{"agt_purge"})
	if err != nil || len(purged) != 1 || purged[0] != "agt_purge" {
		t.Fatalf("healthy purge = %#v, %v", purged, err)
	}
	if got := countRows(t, `SELECT count(*) FROM agents WHERE id IN ('agt_purge', 'agt_keep')`); got != 1 {
		t.Fatalf("remaining agents = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM topics WHERE id = 'top_p'`); got != 0 {
		t.Fatalf("agent topic remains = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM documents WHERE id = 'doc_dedicated'`); got != 0 {
		t.Fatalf("dedicated document remains = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM documents WHERE id = 'doc_shared'`); got != 1 {
		t.Fatalf("shared document removed = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM agent_documents WHERE agent_id = 'agt_keep'`); got != 1 {
		t.Fatalf("other agent binding removed = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM files WHERE id IN ('file_doc', 'file_tool', 'file_share')`); got != 0 {
		t.Fatalf("released files remain = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM files WHERE id = 'file_shared_doc'`); got != 1 {
		t.Fatalf("shared document file removed = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM global_files WHERE hash_id IN ('hash_doc', 'hash_tool')`); got != 0 {
		t.Fatalf("released global files remain = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM chunks WHERE id = '66666666-6666-6666-6666-666666666666'`); got != 0 {
		t.Fatalf("released chunk remains = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM file_chunks WHERE file_id = 'file_doc'`); got != 0 {
		t.Fatalf("released file_chunks remain = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM embeddings WHERE chunk_id = '66666666-6666-6666-6666-666666666666'`); got != 0 {
		t.Fatalf("released embedding remains = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM agent_shares WHERE agent_id = 'agt_purge'`); got != 0 {
		t.Fatalf("share remains = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM agent_share_grants WHERE share_id = $1::uuid`, shareID); got != 0 {
		t.Fatalf("share grant remains = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM knowledge_bases WHERE id = 'kb_agent_space'`); got != 0 {
		t.Fatalf("agent space remains = %d", got)
	}
	if got := nullableScalarString(t, `SELECT knowledge_base_id FROM documents WHERE id = 'doc_space_other'`); got != nil {
		t.Fatalf("space document kept deleted space: %v", got)
	}
	if got := countRows(t, `SELECT count(*) FROM user_connectors WHERE id = $1::uuid`, connAgent); got != 0 {
		t.Fatalf("agent connector remains = %d", got)
	}
	if got := nullableScalarString(t, `SELECT metadata ->> 'mountedByAgentId' FROM user_connectors WHERE id = $1::uuid`, connBase); got != nil {
		t.Fatalf("mounted base connector not unmounted: %v", got)
	}
	if got := countRows(t, `SELECT count(*) FROM trash_items`); got != 0 {
		t.Fatalf("trash registry remains = %d", got)
	}
	if !healthy.has("https://s3/doc") || !healthy.has("https://s3/tool") || !healthy.has("https://s3/share") {
		t.Fatalf("released objects = %v", healthy.urls)
	}
	if healthy.has("https://s3/shared-doc") {
		t.Fatalf("shared document object released: %v", healthy.urls)
	}
	// A second purge is NotFound and idempotent.
	if _, err := healthyStore.PurgeAgents(ctx, []string{"agt_purge"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second purge err = %v", err)
	}
	// EmptyTrash removes the surviving trashed check: agt_keep is still live.
	empty, err := bobWS.EmptyTrash(ctx, "bob")
	if err != nil || len(empty) != 0 {
		t.Fatalf("bob EmptyTrash = %#v, %v", empty, err)
	}
}

func TestAgentStoreTrashRootScopeAndDeletedBy(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	clock := time.Date(2026, 12, 20, 13, 0, 0, 0, time.UTC)
	ctx := context.Background()
	aliceWS := newWorkspaceAgentStore("alice", wsOne, &clock)
	bobWS := newWorkspaceAgentStore("bob", wsOne, &clock)
	alicePersonal := newPersonalAgentStore("alice", &clock)

	for _, id := range []string{"agt_a", "agt_b"} {
		if _, err := aliceWS.Create(ctx, store.CreateAgentInput{
			ID: id, Slug: strPtr(id), Title: strPtr(id), Visibility: "public",
		}); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
	}
	if _, err := alicePersonal.Create(ctx, store.CreateAgentInput{
		ID: "agt_p", Slug: strPtr("p"), Title: strPtr("Personal"), Visibility: "private",
	}); err != nil {
		t.Fatalf("create personal: %v", err)
	}
	if _, err := aliceWS.TrashAgents(ctx, []string{"agt_a"}); err != nil {
		t.Fatalf("alice trash agt_a: %v", err)
	}
	if _, err := bobWS.TrashAgents(ctx, []string{"agt_b"}); err != nil {
		t.Fatalf("bob trash agt_b: %v", err)
	}
	if _, err := alicePersonal.TrashAgents(ctx, []string{"agt_p"}); err != nil {
		t.Fatalf("alice personal trash: %v", err)
	}

	aliceDeletedBy, err := aliceWS.TrashRootDeletedBy(ctx, []string{"agt_a", "agt_b"})
	if err != nil || aliceDeletedBy["agt_a"] != "alice" || aliceDeletedBy["agt_b"] != "bob" {
		t.Fatalf("alice TrashRootDeletedBy = %#v, %v", aliceDeletedBy, err)
	}
	if workspaceDeletedBy, err := aliceWS.TrashRootDeletedBy(
		ctx, []string{"agt_p"},
	); err != nil {
		t.Fatalf("workspace TrashRootDeletedBy personal root: %v", err)
	} else if _, ok := workspaceDeletedBy["agt_p"]; ok {
		t.Fatalf("workspace store saw personal trash root: %#v", workspaceDeletedBy)
	}
	personalDeletedBy, err := alicePersonal.TrashRootDeletedBy(ctx, []string{"agt_p"})
	if err != nil || personalDeletedBy["agt_p"] != "alice" {
		t.Fatalf("personal TrashRootDeletedBy = %#v, %v", personalDeletedBy, err)
	}
	aliceRoots, err := aliceWS.ListTrashRoots(ctx, "agent")
	if err != nil {
		t.Fatalf("alice ListTrashRoots: %v", err)
	}
	ids := make([]string, 0, len(aliceRoots))
	for _, root := range aliceRoots {
		ids = append(ids, root.ResourceID)
	}
	if got := strings.Join(ids, ","); got != "agt_a,agt_b" && got != "agt_b,agt_a" {
		t.Fatalf("alice trash roots = %q", got)
	}
	if _, err := bobWS.EmptyTrash(ctx, "bob"); err != nil {
		t.Fatalf("bob EmptyTrash: %v", err)
	}
	if got := countRows(t, `SELECT count(*) FROM agents WHERE id = 'agt_a' AND is_deleted = true`); got != 1 {
		t.Fatalf("bob empty removed alice deletion = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM agents WHERE id = 'agt_b'`); got != 0 {
		t.Fatalf("bob empty kept own deletion = %d", got)
	}
}
