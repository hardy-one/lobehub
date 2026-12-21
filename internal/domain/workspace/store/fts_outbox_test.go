package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestWorkspaceDeleteFtsOutboxWithRealPG(t *testing.T) {
	resetWorkspaceTables(t)
	mustExecStore(t, `DELETE FROM fts_search_sync_outbox`)
	mustInsertUser(t, "ws-fts-owner")
	t0 := time.Date(2026, 10, 7, 0, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-fts", "ws-fts-owner", "FTS Workspace", "fts-workspace", t0)
	mustExecStore(t, `
		INSERT INTO agents (id, user_id, workspace_id, visibility, slug, title)
		VALUES ('agent_ws_fts', 'ws-fts-owner', 'ws-fts', 'public', 'agent-ws-fts', 'Agent')`)
	mustExecStore(t, `
		INSERT INTO topics (id, user_id, workspace_id, title, agent_id, visibility)
		VALUES ('tpc_ws_fts', 'ws-fts-owner', 'ws-fts', 'Topic', 'agent_ws_fts', 'public')`)
	mustExecStore(t, `
		INSERT INTO messages (id, role, content, user_id, workspace_id, topic_id, agent_id)
		VALUES
			('msg_ws_fts', 'user', 'hello', 'ws-fts-owner', 'ws-fts', 'tpc_ws_fts', 'agent_ws_fts'),
			('msg_ws_tool', 'tool', 'tool output', 'ws-fts-owner', 'ws-fts', 'tpc_ws_fts', 'agent_ws_fts')`)
	mustExecStore(t, `TRUNCATE TABLE fts_search_sync_outbox`)

	workspaces := store.NewWorkspaceStore(
		testDB, store.WorkspaceStoreOptions{UserID: "ws-fts-owner"},
	)
	if affected, err := workspaces.Delete(context.Background(), "ws-fts"); err != nil || affected != 1 {
		t.Fatalf("Delete workspace: affected=%d err=%v", affected, err)
	}

	rows, err := testDB.QueryContext(context.Background(), `
		SELECT entity, document_id, priority
		FROM fts_search_sync_outbox
		ORDER BY entity, document_id`)
	if err != nil {
		t.Fatalf("query fts outbox rows: %v", err)
	}
	defer func() { _ = rows.Close() }()
	got := make(map[string]int16)
	for rows.Next() {
		var entity, documentID string
		var priority int16
		if scanErr := rows.Scan(&entity, &documentID, &priority); scanErr != nil {
			t.Fatalf("scan fts outbox row: %v", scanErr)
		}
		got[entity+":"+documentID] = priority
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate fts outbox rows: %v", err)
	}
	for _, key := range []string{
		"topics:tpc_ws_fts",
		"messages:msg_ws_fts",
		"messages:msg_ws_tool",
	} {
		priority, ok := got[key]
		if !ok {
			t.Fatalf("outbox row %s is missing (have %v)", key, got)
		}
		if priority != 0 {
			t.Fatalf("outbox row %s priority = %d, want 0", key, priority)
		}
	}
	if len(got) != 3 {
		t.Fatalf("outbox rows = %v, want 3 cascade rows", got)
	}
}
