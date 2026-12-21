package store

import (
	"database/sql"
	"time"
)

// ThreadStoreOptions configures a per-request ThreadStore.
type ThreadStoreOptions struct {
	// UserID is the authenticated caller. Personal mode scopes threads by
	// threads.user_id = UserID AND threads.workspace_id IS NULL; workspace mode
	// scopes by threads.workspace_id plus a live visible parent-topic fence.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank. nil or a
	// blank/whitespace-only value selects personal mode.
	WorkspaceID *string
	// IncludeShareVisitor opts in to threads attached to an agent-share visitor
	// topic (topics.sender_id IS NOT NULL). The baseline creator-facing paths
	// exclude visitor topics by default.
	IncludeShareVisitor bool
	// Clock supplies timestamps written by the store. Nil means time.Now.
	Clock func() time.Time
}

// ThreadRecord mirrors one row of public.threads (db/schema.sql:4770-4799).
//
// Nullable columns use pointers so SQL NULL round-trips distinctly from zero
// values. Metadata decodes only when the stored jsonb value is an object; SQL
// NULL, JSON null and non-object JSON yield a nil map. EditorData holds the
// decoded JSON value (nil for SQL NULL).
type ThreadRecord struct {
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

// SoftDeleted reports whether the row carries is_deleted IS TRUE. SQL NULL and
// false both mean live, matching the baseline notTrashed predicate.
func (r *ThreadRecord) SoftDeleted() bool {
	return r != nil && r.IsDeleted != nil && *r.IsDeleted
}

// CreateThreadInput is the writable payload for ThreadStore.Create.
//
// Ownership columns, ID generation (thd_<16>), timestamps and the soft-delete
// pair are owned by the store. Type is required and must be one of the
// baseline THREAD_TYPE values. A nil Status defaults to active, matching
// ThreadModel.create. Empty/blank reference pointers normalize to SQL NULL.
type CreateThreadInput struct {
	ID              string
	Title           *string
	Content         *string
	EditorData      any
	Type            string
	Status          *string
	TopicID         string
	SourceMessageID *string
	ParentThreadID  *string
	ClientID        *string
	AgentID         *string
	GroupID         *string
	Metadata        map[string]any
}

// ThreadUpdate is the patch accepted by ThreadStore.Update.
//
// Omitted (Set=false) fields stay unchanged. ClearOptional clears a nullable
// field to SQL NULL. Type maps to a NOT NULL column and cannot be cleared.
// UpdatedAt is always advanced to the store clock, matching ThreadModel.update.
type ThreadUpdate struct {
	Title           Optional[*string]
	Content         Optional[*string]
	EditorData      Optional[any]
	Type            Optional[*string]
	Status          Optional[*string]
	SourceMessageID Optional[*string]
	ParentThreadID  Optional[*string]
	ClientID        Optional[*string]
	AgentID         Optional[*string]
	GroupID         Optional[*string]
	Metadata        Optional[map[string]any]
}

// QueryThreadsParams configures ThreadStore.Query. TopicID is an optional
// equality filter. ParentThreadID, AgentID and GroupID are tri-state-like: nil
// means no filter, a pointer to an empty string matches the column IS NULL, and
// a non-empty value matches equality. Types and Statuses are positive filters
// validated against the baseline enums. Ordering is updated_at DESC with id ASC
// as a deterministic tie-breaker.
type QueryThreadsParams struct {
	TopicID        *string
	ParentThreadID *string
	AgentID        *string
	GroupID        *string
	Types          []string
	Statuses       []string
	Current        int
	PageSize       int
}

// QueryThreadsResult mirrors a paginated thread list; Total counts all
// matching rows before LIMIT/OFFSET.
type QueryThreadsResult struct {
	Items []*ThreadRecord
	Total int64
}

const (
	// DefaultThreadQueryPageSize is the page size used when PageSize is zero.
	DefaultThreadQueryPageSize = 100
)

// threadColumns is the full public.threads projection in db/schema.sql column
// order shared by SELECT and RETURNING scans.
const threadColumns = `id, title, type, status, topic_id, source_message_id,
	parent_thread_id, user_id, last_active_at, accessed_at, created_at,
	updated_at, client_id, content, editor_data, agent_id, group_id, metadata,
	workspace_id, deleted_at, is_deleted`

func scanThread(row rowScanner) (*ThreadRecord, error) {
	var (
		rec             ThreadRecord
		title           sql.NullString
		status          sql.NullString
		sourceMessageID sql.NullString
		parentThreadID  sql.NullString
		lastActiveAt    sql.NullTime
		clientID        sql.NullString
		content         sql.NullString
		editorRaw       []byte
		agentID         sql.NullString
		groupID         sql.NullString
		metadataRaw     []byte
		workspaceID     sql.NullString
		deletedAt       sql.NullTime
		isDeleted       sql.NullBool
	)
	if err := row.Scan(
		&rec.ID,
		&title,
		&rec.Type,
		&status,
		&rec.TopicID,
		&sourceMessageID,
		&parentThreadID,
		&rec.UserID,
		&lastActiveAt,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
		&clientID,
		&content,
		&editorRaw,
		&agentID,
		&groupID,
		&metadataRaw,
		&workspaceID,
		&deletedAt,
		&isDeleted,
	); err != nil {
		return nil, err
	}
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	editorData, err := decodeJSONValue(editorRaw)
	if err != nil {
		return nil, err
	}
	rec.Title = nullableString(title)
	rec.Status = nullableString(status)
	rec.SourceMessageID = nullableString(sourceMessageID)
	rec.ParentThreadID = nullableString(parentThreadID)
	rec.LastActiveAt = nullableTime(lastActiveAt)
	rec.ClientID = nullableString(clientID)
	rec.Content = nullableString(content)
	rec.EditorData = editorData
	rec.AgentID = nullableString(agentID)
	rec.GroupID = nullableString(groupID)
	rec.Metadata = metadata
	rec.WorkspaceID = nullableString(workspaceID)
	rec.DeletedAt = nullableTime(deletedAt)
	rec.IsDeleted = nullableBool(isDeleted)
	return &rec, nil
}
