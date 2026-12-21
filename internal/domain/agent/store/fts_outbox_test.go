package store_test

import (
	"context"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

type agentFtsOutboxRow struct {
	Entity     string
	DocumentID string
	Priority   int16
	Revision   int64
}

func resetAgentFtsOutboxTest(t *testing.T) {
	t.Helper()
	resetDatabase(t)
	execSQL(t, `TRUNCATE TABLE fts_search_sync_outbox`)
}

func agentFtsOutboxRows(t *testing.T) map[string]agentFtsOutboxRow {
	t.Helper()
	rows, err := pgtest.DB.QueryContext(context.Background(), `
		SELECT entity, document_id, priority, revision
		FROM fts_search_sync_outbox
		ORDER BY entity, document_id`)
	if err != nil {
		t.Fatalf("query fts outbox rows: %v", err)
	}
	result := make(map[string]agentFtsOutboxRow)
	for rows.Next() {
		var row agentFtsOutboxRow
		if scanErr := rows.Scan(&row.Entity, &row.DocumentID, &row.Priority, &row.Revision); scanErr != nil {
			_ = rows.Close()
			t.Fatalf("scan fts outbox row: %v", scanErr)
		}
		result[row.Entity+":"+row.DocumentID] = row
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		t.Fatalf("iterate fts outbox rows: %v", err)
	}
	_ = rows.Close()
	return result
}

func requireAgentOutboxRow(
	t *testing.T,
	rows map[string]agentFtsOutboxRow,
	entity, documentID string,
	priority int16,
) agentFtsOutboxRow {
	t.Helper()
	key := entity + ":" + documentID
	row, ok := rows[key]
	if !ok {
		t.Fatalf("outbox row %s is missing (have %v)", key, rows)
	}
	if row.Priority != priority {
		t.Fatalf("outbox row %s priority = %d, want %d", key, row.Priority, priority)
	}
	if row.Revision <= 0 {
		t.Fatalf("outbox row %s revision = %d, want > 0", key, row.Revision)
	}
	return row
}

func TestAgentPurgeFtsOutboxWithRealPG(t *testing.T) {
	resetAgentFtsOutboxTest(t)
	insertUser(t, "alice")
	ctx := context.Background()

	insertRawAgent(t, "agent_purge", "alice", nil, "public", "agent-purge", false)
	insertRawAgent(t, "agent_other", "alice", nil, "public", "agent-other", false)
	insertTopic(t, "tpc_own", "alice", nil, strPtr("agent_purge"), strPtr("public"))
	insertTopic(t, "tpc_other", "alice", nil, strPtr("agent_other"), strPtr("public"))
	insertMessage(t, "msg_own", "alice", nil, strPtr("tpc_own"), strPtr("agent_purge"))
	insertMessage(t, "msg_detach", "alice", nil, strPtr("tpc_other"), strPtr("agent_purge"))
	execSQL(t, `
		INSERT INTO messages (id, role, content, user_id, topic_id, agent_id)
		VALUES ('msg_tool_detach', 'tool', 'tool output', 'alice', 'tpc_other', 'agent_purge')`)

	agents := store.NewAgentStore(pgtest.DB, store.AgentStoreOptions{UserID: "alice"})
	if _, err := agents.TrashAgents(ctx, []string{"agent_purge"}); err != nil {
		t.Fatalf("TrashAgents: %v", err)
	}
	if rows := agentFtsOutboxRows(t); len(rows) != 0 {
		t.Fatalf("trash agents enqueued outbox rows: %v", rows)
	}

	if _, err := agents.PurgeAgents(ctx, []string{"agent_purge"}); err != nil {
		t.Fatalf("PurgeAgents: %v", err)
	}
	rows := agentFtsOutboxRows(t)
	requireAgentOutboxRow(t, rows, "topics", "tpc_own", 0)
	requireAgentOutboxRow(t, rows, "messages", "msg_own", 0)
	requireAgentOutboxRow(t, rows, "messages", "msg_detach", 10)
	if _, ok := rows["messages:msg_tool_detach"]; ok {
		t.Fatalf("tool message detached from purged agent was enqueued: %v", rows)
	}
}

func TestAgentTransferFtsOutboxWithRealPG(t *testing.T) {
	resetAgentFtsOutboxTest(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx := context.Background()

	insertRawAgent(t, "agent_move", "alice", nil, "public", "agent-move", false)
	insertTopic(t, "tpc_move", "alice", nil, strPtr("agent_move"), strPtr("public"))
	insertMessage(t, "msg_move", "alice", nil, strPtr("tpc_move"), strPtr("agent_move"))
	execSQL(t, `
		INSERT INTO messages (id, role, content, user_id, topic_id, agent_id)
		VALUES ('msg_move_tool', 'tool', 'tool output', 'alice', 'tpc_move', 'agent_move')`)

	agents := store.NewAgentStore(pgtest.DB, store.AgentStoreOptions{UserID: "alice"})
	if _, err := agents.TransferAgents(ctx, store.TransferAgentsInput{
		AgentIDs:     []string{"agent_move"},
		TargetUserID: "bob",
	}); err != nil {
		t.Fatalf("TransferAgents: %v", err)
	}
	rows := agentFtsOutboxRows(t)
	requireAgentOutboxRow(t, rows, "topics", "tpc_move", 0)
	requireAgentOutboxRow(t, rows, "messages", "msg_move", 0)
	if _, ok := rows["messages:msg_move_tool"]; ok {
		t.Fatalf("tool message enqueued on transfer: %v", rows)
	}
}

func TestAgentFtsOutboxRollsBackOnEnqueueFailure(t *testing.T) {
	resetAgentFtsOutboxTest(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx := context.Background()

	insertRawAgent(t, "agent_rollback", "alice", nil, "public", "agent-rollback", false)
	insertTopic(t, "tpc_rollback", "alice", nil, strPtr("agent_rollback"), strPtr("public"))
	insertMessage(t, "msg_rollback", "alice", nil, strPtr("tpc_rollback"), strPtr("agent_rollback"))
	insertRawAgent(t, "agent_transfer_rollback", "alice", nil, "public", "agent-transfer-rollback", false)
	insertTopic(t, "tpc_transfer_rollback", "alice", nil, strPtr("agent_transfer_rollback"), strPtr("public"))
	insertMessage(t, "msg_transfer_rollback", "alice", nil, strPtr("tpc_transfer_rollback"), strPtr("agent_transfer_rollback"))

	agents := store.NewAgentStore(pgtest.DB, store.AgentStoreOptions{UserID: "alice"})
	if _, err := agents.TrashAgents(ctx, []string{"agent_rollback"}); err != nil {
		t.Fatalf("TrashAgents: %v", err)
	}
	execSQL(t, `TRUNCATE TABLE fts_search_sync_outbox`)

	execSQL(t, `CREATE OR REPLACE FUNCTION test_fail_agent_outbox() RETURNS trigger AS $$
		BEGIN
			RAISE EXCEPTION 'agent outbox failure';
		END;
		$$ LANGUAGE plpgsql`)
	execSQL(t, `DROP TRIGGER IF EXISTS test_fail_agent_outbox ON fts_search_sync_outbox`)
	execSQL(t, `CREATE TRIGGER test_fail_agent_outbox
		BEFORE INSERT OR UPDATE ON fts_search_sync_outbox
		FOR EACH ROW EXECUTE FUNCTION test_fail_agent_outbox()`)
	defer func() {
		_, _ = pgtest.DB.ExecContext(
			context.Background(),
			`DROP TRIGGER IF EXISTS test_fail_agent_outbox ON fts_search_sync_outbox`,
		)
	}()

	if _, err := agents.PurgeAgents(ctx, []string{"agent_rollback"}); err == nil {
		t.Fatal("PurgeAgents succeeded despite outbox failure")
	}
	var count int
	if err := pgtest.DB.QueryRowContext(
		ctx, `SELECT count(*) FROM agents WHERE id = 'agent_rollback'`,
	).Scan(&count); err != nil {
		t.Fatalf("count agents: %v", err)
	}
	if count != 1 {
		t.Fatalf("agent row was not rolled back: count=%d", count)
	}
	if err := pgtest.DB.QueryRowContext(
		ctx, `SELECT count(*) FROM topics WHERE id = 'tpc_rollback'`,
	).Scan(&count); err != nil {
		t.Fatalf("count topics: %v", err)
	}
	if count != 1 {
		t.Fatalf("topic row was not rolled back: count=%d", count)
	}
	if err := pgtest.DB.QueryRowContext(
		ctx, `SELECT count(*) FROM messages WHERE id = 'msg_rollback'`,
	).Scan(&count); err != nil {
		t.Fatalf("count messages: %v", err)
	}
	if count != 1 {
		t.Fatalf("message row was not rolled back: count=%d", count)
	}

	if _, err := agents.TransferAgents(ctx, store.TransferAgentsInput{
		AgentIDs:     []string{"agent_transfer_rollback"},
		TargetUserID: "bob",
	}); err == nil {
		t.Fatal("TransferAgents succeeded despite outbox failure")
	}
	var owner string
	if err := pgtest.DB.QueryRowContext(
		ctx, `SELECT user_id FROM agents WHERE id = 'agent_transfer_rollback'`,
	).Scan(&owner); err != nil {
		t.Fatalf("load agent owner: %v", err)
	}
	if owner != "alice" {
		t.Fatalf("agent owner changed despite rollback: %q", owner)
	}
	var topicOwner string
	if err := pgtest.DB.QueryRowContext(
		ctx, `SELECT user_id FROM topics WHERE id = 'tpc_transfer_rollback'`,
	).Scan(&topicOwner); err != nil {
		t.Fatalf("load topic owner: %v", err)
	}
	if topicOwner != "alice" {
		t.Fatalf("topic owner changed despite rollback: %q", topicOwner)
	}
}
