package store_test

import (
	"testing"
	"time"
)

func insertWorkspaceMember(t *testing.T, workspaceID, userID string) {
	t.Helper()
	execSQL(t, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1, $2, 'member')`,
		workspaceID, userID)
}

func insertCommentMessage(t *testing.T, id, topicID, userID string, workspaceID *string, role, content string) {
	t.Helper()
	var ws any
	if workspaceID != nil {
		ws = *workspaceID
	}
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, topic_id, workspace_id)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		id, role, content, userID, topicID, ws)
}

type topicCommentFixture struct {
	ID                  string
	TopicID             string
	MessageID           *string
	ParentCommentID     *string
	AuthorUserID        *string
	WorkspaceID         string
	Content             string
	EditorData          any
	ClientID            string
	AnchorPreview       map[string]any
	DeletedAt           *time.Time
	ModeratedAt         *time.Time
	ModeratedByUserID   *string
	ModerationExpiresAt *time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

func insertTopicCommentRow(t *testing.T, f topicCommentFixture) {
	t.Helper()
	if f.ClientID == "" {
		f.ClientID = "fixture-client"
	}
	if f.WorkspaceID == "" {
		f.WorkspaceID = "ws1"
	}
	if f.CreatedAt.IsZero() {
		f.CreatedAt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	if f.UpdatedAt.IsZero() {
		f.UpdatedAt = f.CreatedAt
	}
	execSQL(t, `INSERT INTO topic_comments (
		id, topic_id, message_id, parent_comment_id, author_user_id,
		workspace_id, content, editor_data, client_id, anchor_preview,
		deleted_at, moderated_at, moderated_by_user_id, moderation_expires_at,
		created_at, updated_at
	) VALUES (
		$1, $2, $3, $4, $5,
		$6, $7, $8::jsonb, $9, $10::jsonb,
		$11, $12, $13, $14,
		$15, $16
	)`,
		f.ID, f.TopicID, nullableFixtureString(f.MessageID), nullableFixtureString(f.ParentCommentID),
		nullableFixtureString(f.AuthorUserID), f.WorkspaceID, f.Content, jsonFixtureArg(t, f.EditorData),
		f.ClientID, optionalFixtureJSONArg(t, f.AnchorPreview), nullableFixtureTime(f.DeletedAt),
		nullableFixtureTime(f.ModeratedAt), nullableFixtureString(f.ModeratedByUserID),
		nullableFixtureTime(f.ModerationExpiresAt), f.CreatedAt, f.UpdatedAt,
	)
}

func nullableFixtureString(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableFixtureTime(value *time.Time) any {
	if value == nil {
		return nil
	}
	return *value
}

type documentFixture struct {
	ID             string
	Title          *string
	Content        *string
	Description    *string
	FileType       string
	Metadata       map[string]any
	TotalCharCount int32
	TotalLineCount int32
	UserID         string
	WorkspaceID    *string
	Visibility     string
	IsDeleted      *bool
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func insertDocumentRow(t *testing.T, f documentFixture) {
	t.Helper()
	if f.FileType == "" {
		f.FileType = "markdown"
	}
	if f.UserID == "" {
		f.UserID = "alice"
	}
	if f.Visibility == "" {
		f.Visibility = "public"
	}
	if f.CreatedAt.IsZero() {
		f.CreatedAt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	if f.UpdatedAt.IsZero() {
		f.UpdatedAt = f.CreatedAt
	}
	execSQL(t, `INSERT INTO documents (
		id, title, content, description, file_type, total_char_count,
		total_line_count, metadata, source_type, source, user_id,
		workspace_id, visibility, is_deleted, created_at, updated_at, accessed_at
	) VALUES (
		$1, $2, $3, $4, $5, $6,
		$7, $8::jsonb, 'api', 'notebook', $9,
		$10, $11, $12, $13, $14, $13
	)`,
		f.ID, nullableFixtureString(f.Title), nullableFixtureString(f.Content),
		nullableFixtureString(f.Description), f.FileType, f.TotalCharCount,
		f.TotalLineCount, optionalFixtureJSONArg(t, f.Metadata), f.UserID,
		nullableFixtureString(f.WorkspaceID), f.Visibility, nullableFixtureBool(f.IsDeleted),
		f.CreatedAt, f.UpdatedAt,
	)
}

func nullableFixtureBool(value *bool) any {
	if value == nil {
		return nil
	}
	return *value
}

func insertTopicDocumentRow(t *testing.T, documentID, topicID, userID string, workspaceID *string, createdAt time.Time) {
	t.Helper()
	if createdAt.IsZero() {
		createdAt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	execSQL(t, `INSERT INTO topic_documents (document_id, topic_id, user_id, workspace_id, created_at)
		VALUES ($1, $2, $3, $4, $5)`,
		documentID, topicID, userID, nullableFixtureString(workspaceID), createdAt)
}

func optionalFixtureJSONArg(t *testing.T, value map[string]any) any {
	t.Helper()
	if value == nil {
		return nil
	}
	return jsonFixtureArg(t, value)
}
