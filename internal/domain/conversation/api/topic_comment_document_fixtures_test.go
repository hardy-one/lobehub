package api_test

import (
	"testing"
	"time"
)

func insertAPIWorkspaceMember(t *testing.T, workspaceID, userID string) {
	t.Helper()
	execSQL(t, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1, $2, 'member')`,
		workspaceID, userID)
}

type apiTopicCommentFixture struct {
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

func insertAPITopicComment(t *testing.T, f apiTopicCommentFixture) {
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
	apiNullableString := func(value *string) any {
		if value == nil {
			return nil
		}
		return *value
	}
	apiNullableTime := func(value *time.Time) any {
		if value == nil {
			return nil
		}
		return *value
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
		f.ID, f.TopicID, apiNullableString(f.MessageID), apiNullableString(f.ParentCommentID),
		apiNullableString(f.AuthorUserID), f.WorkspaceID, f.Content, apiJSONArg(t, f.EditorData),
		f.ClientID, apiOptionalJSONArg(t, f.AnchorPreview), apiNullableTime(f.DeletedAt),
		apiNullableTime(f.ModeratedAt), apiNullableString(f.ModeratedByUserID),
		apiNullableTime(f.ModerationExpiresAt), f.CreatedAt, f.UpdatedAt,
	)
}

type apiDocumentFixture struct {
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

func insertAPIDocument(t *testing.T, f apiDocumentFixture) {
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
	apiNullableString := func(value *string) any {
		if value == nil {
			return nil
		}
		return *value
	}
	var isDeleted any
	if f.IsDeleted != nil {
		isDeleted = *f.IsDeleted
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
		f.ID, apiNullableString(f.Title), apiNullableString(f.Content),
		apiNullableString(f.Description), f.FileType, f.TotalCharCount,
		f.TotalLineCount, apiOptionalJSONArg(t, f.Metadata), f.UserID,
		apiNullableString(f.WorkspaceID), f.Visibility, isDeleted,
		f.CreatedAt, f.UpdatedAt,
	)
}

func insertAPITopicDocument(
	t *testing.T,
	documentID, topicID, userID string,
	workspaceID *string,
	createdAt time.Time,
) {
	t.Helper()
	if createdAt.IsZero() {
		createdAt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	var ws any
	if workspaceID != nil {
		ws = *workspaceID
	}
	execSQL(t, `INSERT INTO topic_documents (document_id, topic_id, user_id, workspace_id, created_at)
		VALUES ($1, $2, $3, $4, $5)`, documentID, topicID, userID, ws, createdAt)
}

func timePtr(value time.Time) *time.Time { return &value }

func apiOptionalJSONArg(t *testing.T, value map[string]any) any {
	t.Helper()
	if value == nil {
		return nil
	}
	return apiJSONArg(t, value)
}
