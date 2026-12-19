package store_test

import (
	"database/sql"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

type messageFixture struct {
	ID             string
	Role           string
	Content        *string
	EditorData     any
	Summary        *string
	Reasoning      any
	Search         any
	Metadata       map[string]any
	Usage          map[string]any
	Model          *string
	Provider       *string
	Favorite       *bool
	Error          any
	Tools          any
	TraceID        *string
	ObservationID  *string
	ClientID       *string
	UserID         string
	SessionID      *string
	TopicID        *string
	ThreadID       *string
	ParentID       *string
	QuotaID        *string
	AgentID        *string
	GroupID        *string
	TargetID       *string
	MessageGroupID *string
	WorkspaceID    *string
	DeletedAt      *time.Time
	IsDeleted      *bool
	CreatedAt      time.Time
	UpdatedAt      time.Time
	AccessedAt     time.Time
}

func anyValue(value any) any {
	if value == nil {
		return nil
	}
	return value
}

func insertMessageFixture(t *testing.T, fixture messageFixture) {
	t.Helper()
	if fixture.Role == "" {
		fixture.Role = "user"
	}
	if fixture.UserID == "" {
		fixture.UserID = "alice"
	}
	if fixture.CreatedAt.IsZero() {
		fixture.CreatedAt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	if fixture.UpdatedAt.IsZero() {
		fixture.UpdatedAt = fixture.CreatedAt
	}
	if fixture.AccessedAt.IsZero() {
		fixture.AccessedAt = fixture.CreatedAt
	}
	favorite := any(false)
	if fixture.Favorite != nil {
		favorite = *fixture.Favorite
	}
	var (
		content, summary, model, provider, traceID, observationID, clientID any
		sessionID, topicID, threadID, parentID, quotaID, agentID, groupID   any
		targetID, messageGroupID, workspaceID, deletedAt, isDeleted         any
	)
	if fixture.Content != nil {
		content = *fixture.Content
	}
	if fixture.Summary != nil {
		summary = *fixture.Summary
	}
	if fixture.Model != nil {
		model = *fixture.Model
	}
	if fixture.Provider != nil {
		provider = *fixture.Provider
	}
	if fixture.TraceID != nil {
		traceID = *fixture.TraceID
	}
	if fixture.ObservationID != nil {
		observationID = *fixture.ObservationID
	}
	if fixture.ClientID != nil {
		clientID = *fixture.ClientID
	}
	if fixture.SessionID != nil {
		sessionID = *fixture.SessionID
	}
	if fixture.TopicID != nil {
		topicID = *fixture.TopicID
	}
	if fixture.ThreadID != nil {
		threadID = *fixture.ThreadID
	}
	if fixture.ParentID != nil {
		parentID = *fixture.ParentID
	}
	if fixture.QuotaID != nil {
		quotaID = *fixture.QuotaID
	}
	if fixture.AgentID != nil {
		agentID = *fixture.AgentID
	}
	if fixture.GroupID != nil {
		groupID = *fixture.GroupID
	}
	if fixture.TargetID != nil {
		targetID = *fixture.TargetID
	}
	if fixture.MessageGroupID != nil {
		messageGroupID = *fixture.MessageGroupID
	}
	if fixture.WorkspaceID != nil {
		workspaceID = *fixture.WorkspaceID
	}
	if fixture.DeletedAt != nil {
		deletedAt = *fixture.DeletedAt
	}
	if fixture.IsDeleted != nil {
		isDeleted = *fixture.IsDeleted
	}
	execSQL(t, `INSERT INTO messages (
		id, role, content, editor_data, summary, reasoning, search, metadata,
		usage, model, provider, favorite, error, tools, trace_id, observation_id,
		client_id, user_id, session_id, topic_id, thread_id, parent_id, quota_id,
		agent_id, group_id, target_id, message_group_id, workspace_id, deleted_at,
		is_deleted, created_at, updated_at, accessed_at
	) VALUES (
		$1, $2, $3, $4::jsonb, $5, $6::jsonb, $7::jsonb, $8::jsonb,
		$9::jsonb, $10, $11, $12, $13::jsonb, $14::jsonb, $15, $16,
		$17, $18, $19, $20, $21, $22, $23,
		$24, $25, $26, $27, $28, $29,
		$30, $31, $32, $33
	)`,
		fixture.ID, fixture.Role, content,
		jsonFixtureArg(t, fixture.EditorData), summary,
		jsonFixtureArg(t, fixture.Reasoning), jsonFixtureArg(t, fixture.Search),
		jsonFixtureArg(t, fixture.Metadata), jsonFixtureArg(t, fixture.Usage),
		model, provider, favorite,
		jsonFixtureArg(t, fixture.Error), jsonFixtureArg(t, fixture.Tools),
		traceID, observationID, clientID, fixture.UserID, sessionID, topicID,
		threadID, parentID, quotaID, agentID, groupID, targetID, messageGroupID,
		workspaceID, deletedAt, isDeleted, fixture.CreatedAt, fixture.UpdatedAt,
		fixture.AccessedAt,
	)
}

func insertThreadFixture(
	t *testing.T,
	id, topicID, userID string,
	workspaceID *string,
	threadType string,
	sourceMessageID *string,
	deleted bool,
) {
	t.Helper()
	if threadType == "" {
		threadType = "continuation"
	}
	var ws, source, deletedAt, isDeleted any
	if workspaceID != nil {
		ws = *workspaceID
	}
	if sourceMessageID != nil {
		source = *sourceMessageID
	}
	if deleted {
		deletedAt = time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
		isDeleted = true
	}
	execSQL(t, `INSERT INTO threads (id, type, topic_id, source_message_id, user_id, workspace_id, deleted_at, is_deleted)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		id, threadType, topicID, source, userID, ws, deletedAt, isDeleted)
}

func insertMessagePluginFixture(
	t *testing.T,
	id, toolCallID, userID string,
	workspaceID *string,
) {
	t.Helper()
	var ws any
	if workspaceID != nil {
		ws = *workspaceID
	}
	execSQL(t, `INSERT INTO message_plugins (id, tool_call_id, user_id, workspace_id)
		VALUES ($1, $2, $3, $4)`, id, toolCallID, userID, ws)
}

func insertMessageGroupFixture(
	t *testing.T,
	id, taskID, userID string,
	workspaceID *string,
) {
	t.Helper()
	var ws, topicID any
	if workspaceID != nil {
		ws = *workspaceID
	}
	if taskID != "" {
		topicID = taskID
	}
	execSQL(t, `INSERT INTO message_groups (id, topic_id, user_id, workspace_id)
		VALUES ($1, $2, $3, $4)`, id, topicID, userID, ws)
}

func messageIDs(records []*store.MessageRecord) []string {
	ids := make([]string, len(records))
	for i, record := range records {
		ids[i] = record.ID
	}
	return ids
}

func countMessages(t *testing.T, where string, args ...any) int {
	t.Helper()
	query := "SELECT count(*) FROM messages"
	if where != "" {
		query += " WHERE " + where
	}
	var count int
	if err := testDB.QueryRowContext(testContext(t), query, args...).Scan(&count); err != nil {
		t.Fatalf("count messages: %v", err)
	}
	return count
}

func queryMessageDeleted(t *testing.T, id string) (sql.NullTime, sql.NullBool) {
	t.Helper()
	var deletedAt sql.NullTime
	var isDeleted sql.NullBool
	if err := testDB.QueryRowContext(testContext(t),
		`SELECT deleted_at, is_deleted FROM messages WHERE id = $1`, id,
	).Scan(&deletedAt, &isDeleted); err != nil {
		t.Fatalf("query message deleted columns: %v", err)
	}
	return deletedAt, isDeleted
}

func queryMessageParent(t *testing.T, id string) *string {
	t.Helper()
	var parent sql.NullString
	if err := testDB.QueryRowContext(testContext(t),
		`SELECT parent_id FROM messages WHERE id = $1`, id,
	).Scan(&parent); err != nil {
		t.Fatalf("query message parent: %v", err)
	}
	if !parent.Valid {
		return nil
	}
	value := parent.String
	return &value
}

func queryMessageExists(t *testing.T, id string) bool {
	t.Helper()
	var exists bool
	if err := testDB.QueryRowContext(testContext(t),
		`SELECT EXISTS (SELECT 1 FROM messages WHERE id = $1)`, id,
	).Scan(&exists); err != nil {
		t.Fatalf("query message exists: %v", err)
	}
	return exists
}
