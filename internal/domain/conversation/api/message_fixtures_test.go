package api_test

import (
	"encoding/json"
	"testing"
	"time"
)

type apiMessageFixture struct {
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

func apiJSONArg(t *testing.T, value any) any {
	t.Helper()
	if value == nil {
		return nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal fixture json: %v", err)
	}
	return string(encoded)
}

func insertAPIMessage(t *testing.T, fixture apiMessageFixture) {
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
	var (
		content, summary, model, provider, traceID, observationID, clientID any
		sessionID, topicID, threadID, parentID, quotaID, agentID, groupID   any
		targetID, messageGroupID, workspaceID, deletedAt, isDeleted         any
		favorite                                                            any = false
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
	if fixture.Favorite != nil {
		favorite = *fixture.Favorite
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
		fixture.ID, fixture.Role, content, apiJSONArg(t, fixture.EditorData), summary,
		apiJSONArg(t, fixture.Reasoning), apiJSONArg(t, fixture.Search),
		apiJSONArg(t, fixture.Metadata), apiJSONArg(t, fixture.Usage),
		model, provider, favorite, apiJSONArg(t, fixture.Error), apiJSONArg(t, fixture.Tools),
		traceID, observationID, clientID, fixture.UserID, sessionID, topicID, threadID,
		parentID, quotaID, agentID, groupID, targetID, messageGroupID, workspaceID,
		deletedAt, isDeleted, fixture.CreatedAt, fixture.UpdatedAt, fixture.AccessedAt,
	)
}

func insertAPIThread(
	t *testing.T,
	id, topicID, userID, threadType string,
	sourceMessageID *string,
	workspaceID *string,
) {
	t.Helper()
	if threadType == "" {
		threadType = "continuation"
	}
	var source, ws any
	if sourceMessageID != nil {
		source = *sourceMessageID
	}
	if workspaceID != nil {
		ws = *workspaceID
	}
	execSQL(t, `INSERT INTO threads (id, type, topic_id, source_message_id, user_id, workspace_id)
		VALUES ($1, $2, $3, $4, $5, $6)`, id, threadType, topicID, source, userID, ws)
}

func insertAPIMessagePlugin(t *testing.T, id, toolCallID, userID string, workspaceID *string) {
	t.Helper()
	var ws any
	if workspaceID != nil {
		ws = *workspaceID
	}
	execSQL(t, `INSERT INTO message_plugins (id, tool_call_id, user_id, workspace_id)
		VALUES ($1, $2, $3, $4)`, id, toolCallID, userID, ws)
}

func insertAPIMessageGroup(t *testing.T, id, topicID, userID string, workspaceID *string) {
	t.Helper()
	var ws, topic any
	if workspaceID != nil {
		ws = *workspaceID
	}
	if topicID != "" {
		topic = topicID
	}
	execSQL(t, `INSERT INTO message_groups (id, topic_id, user_id, workspace_id)
		VALUES ($1, $2, $3, $4)`, id, topic, userID, ws)
}

func insertAPITopic(t *testing.T, id, userID string, workspaceID, visibility, senderID *string) {
	t.Helper()
	var ws, visibilityValue, sender any
	if workspaceID != nil {
		ws = *workspaceID
	}
	if visibility != nil {
		visibilityValue = *visibility
	}
	if senderID != nil {
		sender = *senderID
	}
	execSQL(t, `INSERT INTO topics (id, user_id, workspace_id, visibility, sender_id)
		VALUES ($1, $2, $3, $4, $5)`, id, userID, ws, visibilityValue, sender)
}
