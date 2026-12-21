package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// TopicCommentStoreOptions configures a per-request TopicCommentStore.
type TopicCommentStoreOptions struct {
	// UserID is the authenticated caller. Comments are workspace-only; the
	// caller must be in a workspace scope or every write/read is rejected.
	UserID string
	// WorkspaceID is required. Comments are denormalized with the parent
	// topic's workspace and every query is scoped by it.
	WorkspaceID *string
	// Clock supplies timestamps written by the store. Nil means time.Now.
	Clock func() time.Time
}

// TopicCommentReadOptions controls moderated-row visibility on read paths.
type TopicCommentReadOptions struct {
	// IncludeAllModerated includes recoverable owner-moderated rows regardless
	// of author/live-reply state (baseline TopicCommentReadOptions).
	IncludeAllModerated bool
}

// TopicCommentRecord mirrors one row of public.topic_comments
// (db/schema.sql:4849-4871).
type TopicCommentRecord struct {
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

// CreateTopicCommentInput is the writable payload for TopicCommentStore.Create.
type CreateTopicCommentInput struct {
	TopicID    string
	ClientID   string
	Content    string
	EditorData any
	MessageID  *string
	// ParentCommentID targets a top-level comment for single-level threading.
	ParentCommentID *string
	// MentionedUserIDs are candidate mention targets (untrusted client
	// editorData); the store keeps only distinct non-self active workspace
	// members.
	MentionedUserIDs []string
}

// CreateTopicCommentResult reports the created or existing idempotent comment.
type CreateTopicCommentResult struct {
	Comment             *TopicCommentRecord
	IsDuplicate         bool
	AddedMentionUserIDs []string
}

// UpdateTopicCommentInput is the partial update accepted by Update. At least
// one of Content/EditorData is required by the service layer; MentionedUserIDs
// is derived from EditorData by the service when EditorData is set.
type UpdateTopicCommentInput struct {
	Content          Optional[string]
	EditorData       Optional[any]
	MentionedUserIDs Optional[[]string]
}

// UpdateTopicCommentResult reports the updated comment and newly added
// mention targets (for notification callers; delivery itself is out of scope).
type UpdateTopicCommentResult struct {
	Comment             *TopicCommentRecord
	AddedMentionUserIDs []string
}

// ListTopicCommentThreadsParams configures root-thread pagination.
type ListTopicCommentThreadsParams struct {
	TopicID   string
	MessageID *string
	Cursor    string
	Limit     int
}

// TopicCommentThread is one root comment with its live reply count.
type TopicCommentThread struct {
	Root       *TopicCommentRecord
	ReplyCount int64
}

// TopicCommentThreadPage is one page of root comment threads.
type TopicCommentThreadPage struct {
	Items      []TopicCommentThread
	NextCursor string
}

// ListTopicCommentRepliesParams configures reply pagination.
type ListTopicCommentRepliesParams struct {
	RootCommentID string
	Cursor        string
	Limit         int
}

// TopicCommentReplyPage is one page of replies.
type TopicCommentReplyPage struct {
	Items      []*TopicCommentRecord
	NextCursor string
	Total      *int64
}

// TopicCommentSummary aggregates live comments for a topic.
type TopicCommentSummary struct {
	Total          int64
	CountByMessage map[string]int64
}

// TopicCommentMentionRecord mirrors one public.topic_comment_mentions row.
type TopicCommentMentionRecord struct {
	ID              string
	CommentID       string
	MentionedUserID string
	WorkspaceID     string
	CreatedAt       time.Time
}

const (
	// DefaultTopicCommentThreadLimit matches TopicCommentModel.listThreads.
	DefaultTopicCommentThreadLimit = 20
	// DefaultTopicCommentReplyLimit matches TopicCommentModel.listReplies.
	DefaultTopicCommentReplyLimit = 50
	// TopicCommentModerationRecovery is the 30-day recovery window after an
	// owner removes a comment.
	TopicCommentModerationRecovery = 30 * 24 * time.Hour
)

// topicCommentColumns is the full public.topic_comments projection in
// db/schema.sql column order shared by SELECT and RETURNING scans.
const topicCommentColumns = `id, topic_id, message_id, parent_comment_id,
	author_user_id, workspace_id, content, editor_data, client_id,
	anchor_preview, deleted_at, moderated_at, moderated_by_user_id,
	moderation_expires_at, created_at, updated_at`

// TopicCommentStore is the PostgreSQL store for public.topic_comments (and its
// mention rows). It is immutable after construction and safe for concurrent
// use; construct one per request so UserID and WorkspaceID never leak across
// requests.
type TopicCommentStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewTopicCommentStore creates a per-request topic-comment store. A nil db is
// accepted; every operation then returns ErrNilDB.
func NewTopicCommentStore(db *sql.DB, opts TopicCommentStoreOptions) *TopicCommentStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &TopicCommentStore{
		db:          db,
		userID:      opts.UserID,
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func (s *TopicCommentStore) ready(op string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if strings.TrimSpace(s.workspaceID) == "" {
		return invalidInputError(op, "workspace id is required for topic comments")
	}
	if strings.TrimSpace(s.userID) == "" {
		return invalidInputError(op, "user id is required")
	}
	return nil
}

func conflictError(op, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindConflict,
		Sentinels: []error{ErrConflict},
		cause:     fmt.Errorf("%s", detail),
	}
}

func scanTopicComment(row rowScanner) (*TopicCommentRecord, error) {
	var (
		rec                 TopicCommentRecord
		messageID           sql.NullString
		parentCommentID     sql.NullString
		authorUserID        sql.NullString
		editorRaw           []byte
		anchorRaw           []byte
		deletedAt           sql.NullTime
		moderatedAt         sql.NullTime
		moderatedByUserID   sql.NullString
		moderationExpiresAt sql.NullTime
	)
	if err := row.Scan(
		&rec.ID,
		&rec.TopicID,
		&messageID,
		&parentCommentID,
		&authorUserID,
		&rec.WorkspaceID,
		&rec.Content,
		&editorRaw,
		&rec.ClientID,
		&anchorRaw,
		&deletedAt,
		&moderatedAt,
		&moderatedByUserID,
		&moderationExpiresAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	editorData, err := decodeJSONValue(editorRaw)
	if err != nil {
		return nil, err
	}
	anchorPreview, err := decodeJSONObject(anchorRaw)
	if err != nil {
		return nil, err
	}
	rec.MessageID = nullableString(messageID)
	rec.ParentCommentID = nullableString(parentCommentID)
	rec.AuthorUserID = nullableString(authorUserID)
	rec.EditorData = editorData
	rec.AnchorPreview = anchorPreview
	rec.DeletedAt = nullableTime(deletedAt)
	rec.ModeratedAt = nullableTime(moderatedAt)
	rec.ModeratedByUserID = nullableString(moderatedByUserID)
	rec.ModerationExpiresAt = nullableTime(moderationExpiresAt)
	return &rec, nil
}

func scanTopicCommentMention(row rowScanner) (*TopicCommentMentionRecord, error) {
	var rec TopicCommentMentionRecord
	if err := row.Scan(
		&rec.ID,
		&rec.CommentID,
		&rec.MentionedUserID,
		&rec.WorkspaceID,
		&rec.CreatedAt,
	); err != nil {
		return nil, err
	}
	return &rec, nil
}

type topicCommentCursor struct {
	CreatedAt time.Time
	ID        string
}

func encodeTopicCommentCursor(createdAt time.Time, id string) string {
	return createdAt.UTC().Format(time.RFC3339Nano) + "|" + id
}

func decodeTopicCommentCursor(cursor string) (topicCommentCursor, bool) {
	if cursor == "" {
		return topicCommentCursor{}, false
	}
	separator := strings.LastIndex(cursor, "|")
	if separator <= 0 || separator == len(cursor)-1 {
		return topicCommentCursor{}, false
	}
	parsed, err := time.Parse(time.RFC3339Nano, cursor[:separator])
	if err != nil {
		return topicCommentCursor{}, false
	}
	return topicCommentCursor{CreatedAt: parsed, ID: cursor[separator+1:]}, true
}

func newTopicCommentID() (string, error) {
	generated, err := kernel.NewPrefixedID(kernel.NamespaceTopicComments)
	if err != nil {
		return "", err
	}
	return generated.String(), nil
}

func encodeAnchorPreviewArg(value map[string]any) (any, error) {
	if value == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode anchor preview: %w", err)
	}
	return string(encoded), nil
}

func normalizeOptionalCommentRef(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func validateTopicCommentInput(op string, input CreateTopicCommentInput) (CreateTopicCommentInput, error) {
	topicID := strings.TrimSpace(input.TopicID)
	if topicID == "" {
		return CreateTopicCommentInput{}, invalidInputError(op, "topic id is required")
	}
	clientID, ok := core.NormalizeTopicCommentClientID(input.ClientID)
	if !ok {
		return CreateTopicCommentInput{}, invalidInputError(op, "client id is required and must be at most 255 characters")
	}
	content, ok := core.NormalizeTopicCommentContent(input.Content)
	if !ok {
		return CreateTopicCommentInput{}, invalidInputError(op, "content is required and must be at most 10000 characters")
	}
	if !core.ValidateTopicCommentEditorData(input.EditorData) {
		return CreateTopicCommentInput{}, invalidInputError(op, "editorData must not exceed 128 KiB")
	}
	input.TopicID = topicID
	input.ClientID = clientID
	input.Content = content
	input.MessageID = normalizeOptionalCommentRef(input.MessageID)
	input.ParentCommentID = normalizeOptionalCommentRef(input.ParentCommentID)
	if input.ParentCommentID != nil && input.MessageID != nil {
		return CreateTopicCommentInput{}, invalidInputError(op, "a reply cannot anchor to a message")
	}
	return input, nil
}
