package store_test

import (
	"testing"
	"time"
)

type threadFixture struct {
	ID              string
	Title           *string
	Content         *string
	EditorData      any
	Type            string
	Status          *string
	TopicID         string
	SourceMessageID *string
	ParentThreadID  *string
	UserID          string
	LastActiveAt    *time.Time
	AccessedAt      time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
	ClientID        *string
	AgentID         *string
	GroupID         *string
	Metadata        map[string]any
	WorkspaceID     *string
	DeletedAt       *time.Time
	IsDeleted       *bool
}

func insertThreadRow(t *testing.T, f threadFixture) {
	t.Helper()
	if f.Type == "" {
		f.Type = "continuation"
	}
	if f.UserID == "" {
		f.UserID = "alice"
	}
	if f.CreatedAt.IsZero() {
		f.CreatedAt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	if f.UpdatedAt.IsZero() {
		f.UpdatedAt = f.CreatedAt
	}
	if f.AccessedAt.IsZero() {
		f.AccessedAt = f.CreatedAt
	}
	var (
		title, content, status, source, parent any
		clientID, agentID, groupID, workspace  any
		lastActive, deletedAt, isDeleted       any
	)
	if f.Title != nil {
		title = *f.Title
	}
	if f.Content != nil {
		content = *f.Content
	}
	if f.Status != nil {
		status = *f.Status
	}
	if f.SourceMessageID != nil {
		source = *f.SourceMessageID
	}
	if f.ParentThreadID != nil {
		parent = *f.ParentThreadID
	}
	if f.ClientID != nil {
		clientID = *f.ClientID
	}
	if f.AgentID != nil {
		agentID = *f.AgentID
	}
	if f.GroupID != nil {
		groupID = *f.GroupID
	}
	if f.WorkspaceID != nil {
		workspace = *f.WorkspaceID
	}
	if f.LastActiveAt != nil {
		lastActive = *f.LastActiveAt
	}
	if f.DeletedAt != nil {
		deletedAt = *f.DeletedAt
	}
	if f.IsDeleted != nil {
		isDeleted = *f.IsDeleted
	}
	execSQL(t, `INSERT INTO threads (
		id, title, content, editor_data, type, status, topic_id,
		source_message_id, parent_thread_id, user_id, last_active_at,
		accessed_at, created_at, updated_at, client_id, agent_id, group_id,
		metadata, workspace_id, deleted_at, is_deleted
	) VALUES (
		$1, $2, $3, $4::jsonb, $5, $6, $7,
		$8, $9, $10, $11,
		$12, $13, $14, $15, $16, $17,
		$18::jsonb, $19, $20, $21
	)`,
		f.ID, title, content, jsonFixtureArg(t, f.EditorData), f.Type, status, f.TopicID,
		source, parent, f.UserID, lastActive,
		f.AccessedAt, f.CreatedAt, f.UpdatedAt, clientID, agentID, groupID,
		jsonFixtureArg(t, f.Metadata), workspace, deletedAt, isDeleted,
	)
}

func insertTopicShareRow(t *testing.T, f topicShareFixture) {
	t.Helper()
	if f.Visibility == "" {
		f.Visibility = "private"
	}
	if f.CreatedAt.IsZero() {
		f.CreatedAt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	if f.UpdatedAt.IsZero() {
		f.UpdatedAt = f.CreatedAt
	}
	if f.AccessedAt.IsZero() {
		f.AccessedAt = f.CreatedAt
	}
	var workspace any
	if f.WorkspaceID != nil {
		workspace = *f.WorkspaceID
	}
	execSQL(t, `INSERT INTO topic_shares (
		id, topic_id, user_id, visibility, page_view_count, accessed_at,
		created_at, updated_at, workspace_id
	) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		f.ID, f.TopicID, f.UserID, f.Visibility, f.PageViewCount,
		f.AccessedAt, f.CreatedAt, f.UpdatedAt, workspace,
	)
}

type topicShareFixture struct {
	ID            string
	TopicID       string
	UserID        string
	Visibility    string
	PageViewCount int32
	AccessedAt    time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
	WorkspaceID   *string
}
