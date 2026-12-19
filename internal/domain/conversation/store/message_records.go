package store

import (
	"database/sql"
	"time"
)

// MessageStoreOptions configures a per-request MessageStore.
type MessageStoreOptions struct {
	// UserID is the authenticated caller. Personal-mode access requires
	// messages.user_id = UserID AND messages.workspace_id IS NULL; workspace
	// mode scopes messages by workspace_id.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank. nil or a
	// blank/whitespace-only value selects personal mode, matching
	// normalizeWorkspaceId in packages/database/src/utils/workspace.ts.
	WorkspaceID *string
	// IncludeShareVisitor opts in to messages attached to an agent-share
	// visitor topic (topics.sender_id IS NOT NULL). The baseline
	// MessageModelOptions default is false: ordinary creator-facing reads and
	// writes exclude them.
	IncludeShareVisitor bool
	// Clock supplies timestamps written by the store. Nil means time.Now.
	Clock func() time.Time
}

// MessageRecord mirrors one row of public.messages (db/schema.sql:3462-3501).
//
// Nullable columns use pointers so SQL NULL round-trips distinctly from zero
// values. Metadata and Usage are decoded only when the stored jsonb value is
// an object; SQL NULL, JSON null and non-object JSON yield a nil map.
// EditorData, Error, Tools, Reasoning and Search hold the decoded JSON value
// (nil for SQL NULL or JSON null). Favorite and IsDeleted keep their
// three-value NULL state; use SoftDeleted for the baseline is_deleted IS TRUE
// predicate.
type MessageRecord struct {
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

// SoftDeleted reports whether the row carries is_deleted IS TRUE. SQL NULL and
// false both mean live, matching the baseline notTrashed predicate.
func (r *MessageRecord) SoftDeleted() bool {
	return r != nil && r.IsDeleted != nil && *r.IsDeleted
}

// CreateMessageInput is the writable payload for MessageStore.Create.
//
// UserID, WorkspaceID, id generation (msg_<18>), accessed_at and the
// soft-delete pair are owned by the store. Role is required and must be one of
// the baseline message roles. A nil Favorite writes false (the schema default
// is false). Content is sanitized of NUL bytes; metadata.usage is promoted to
// the dedicated usage column (and stripped from metadata); a non-empty GroupID
// clears SessionID, matching MessageModel.create. Empty/blank reference
// pointers normalize to SQL NULL.
type CreateMessageInput struct {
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
	SessionID      *string
	TopicID        *string
	ThreadID       *string
	ParentID       *string
	QuotaID        *string
	AgentID        *string
	GroupID        *string
	TargetID       *string
	MessageGroupID *string
	CreatedAt      *time.Time
	UpdatedAt      *time.Time
}

// MessageUpdate is the patch accepted by MessageStore.Update. Omitted
// (Set=false) fields stay unchanged; ClearOptional clears a nullable field to
// SQL NULL. Role maps to a NOT NULL column and cannot be cleared.
//
// Metadata and Usage follow MessageModel.update: metadata patches are deep
// merged, metadata.usage is promoted into the usage column (explicit Usage
// wins), and metadata.usage is removed from the merged metadata when a usage
// is written. UpdatedAt is not modified (baseline message writes do not
// advance it).
type MessageUpdate struct {
	Role          Optional[*string]
	Content       Optional[*string]
	EditorData    Optional[any]
	Summary       Optional[*string]
	Reasoning     Optional[any]
	Search        Optional[any]
	Metadata      Optional[map[string]any]
	Usage         Optional[map[string]any]
	Model         Optional[*string]
	Provider      Optional[*string]
	Error         Optional[any]
	Tools         Optional[any]
	TraceID       Optional[*string]
	ObservationID Optional[*string]
}

// MessageCursor is the half-open (created_at, id) upper bound used for older
// message pages, mirroring QueryMessageParams.before.
type MessageCursor struct {
	CreatedAt time.Time
	ID        string
}

// QueryMessagesParams mirrors the supported subset of QueryMessageParams in
// packages/types/src/message/db/params.ts and MessageModel.query.
//
// TopicID, SessionID, GroupID and ThreadID follow the baseline match rules:
// absent or empty matches SQL NULL, non-empty matches equality, and a
// non-empty ThreadID selects the thread plus its parent messages according to
// the thread type. AgentID applies buildAgentCondition (direct agent id or the
// legacy associated session, plus inbox root rows). ThreadID takes precedence
// over GroupID; GroupID takes precedence over the standard session/topic
// branch, matching the branch order in MessageModel.query.
//
// ParentID, Role and MessageGroupID are native filters: ParentID nil means no
// filter (present empty matches NULL), Role applies only when non-empty, and
// MessageGroupID nil excludes grouped rows like MessageModel.query while a
// non-empty value selects that group.
type QueryMessagesParams struct {
	TopicID        *string
	SessionID      *string
	GroupID        *string
	ThreadID       *string
	AgentID        *string
	ParentID       *string
	Role           *string
	MessageGroupID *string
	Before         *MessageCursor
	Current        int
	PageSize       int
}

// QueryMessagesResult is the page returned by Query. Items are ordered oldest
// to newest inside the page (message created_at ASC, id ASC) after the
// baseline newest-first page fetch, and Total counts matching rows before
// LIMIT/OFFSET (including the Before cursor when present).
type QueryMessagesResult struct {
	Items []*MessageRecord
	Total int64
}

const (
	// DefaultMessageQueryPageSize mirrors QueryMessageParams.pageSize default
	// in MessageModel.query / queryWithWhere.
	DefaultMessageQueryPageSize = 1000
)

// MessageTreeNode is the lightweight tree link projection returned by
// QueryTopicMessageTree (id, parent_id, message_group_id).
type MessageTreeNode struct {
	ID             string
	ParentID       *string
	MessageGroupID *string
}

// MessageSoftDeleteOptions configures recycle-bin stamps.
type MessageSoftDeleteOptions struct {
	// DeletedAt is shared by every stamped row. Zero uses the store clock.
	DeletedAt time.Time
}

// SoftDeletedMessage mirrors the baseline SoftDeletedMessage entry returned by
// MessageModel.softDeleteMessages: the stamped row identity, its tree parent,
// the requesting row that pulled in a tool companion (OwnerID), the parent
// topic's project id, and the live children re-parented away from it.
type SoftDeletedMessage struct {
	ID          string
	ParentID    *string
	TopicID     *string
	ProjectID   *string
	Role        string
	Content     *string
	OwnerID     *string
	IsCompanion bool
	ChildIDs    []string
}

// RestoreMessageEntry names one trashed message to restore and the live child
// ids that were re-parented at trash time.
type RestoreMessageEntry struct {
	ID       string
	ChildIDs []string
}

// messageColumns is the full public.messages projection in a fixed order
// shared by SELECT and RETURNING scans.
const messageColumns = `id, role, content, editor_data, summary, reasoning, search,
	metadata, usage, model, provider, favorite, error, tools, trace_id,
	observation_id, client_id, user_id, session_id, topic_id, thread_id,
	parent_id, quota_id, agent_id, group_id, target_id, message_group_id,
	workspace_id, deleted_at, is_deleted, created_at, updated_at, accessed_at`

func scanMessage(row rowScanner) (*MessageRecord, error) {
	var (
		rec            MessageRecord
		content        sql.NullString
		editorRaw      []byte
		summary        sql.NullString
		reasoningRaw   []byte
		searchRaw      []byte
		metadataRaw    []byte
		usageRaw       []byte
		model          sql.NullString
		provider       sql.NullString
		favorite       sql.NullBool
		errorRaw       []byte
		toolsRaw       []byte
		traceID        sql.NullString
		observationID  sql.NullString
		clientID       sql.NullString
		sessionID      sql.NullString
		topicID        sql.NullString
		threadID       sql.NullString
		parentID       sql.NullString
		quotaID        sql.NullString
		agentID        sql.NullString
		groupID        sql.NullString
		targetID       sql.NullString
		messageGroupID sql.NullString
		workspaceID    sql.NullString
		deletedAt      sql.NullTime
		isDeleted      sql.NullBool
	)
	if err := row.Scan(
		&rec.ID,
		&rec.Role,
		&content,
		&editorRaw,
		&summary,
		&reasoningRaw,
		&searchRaw,
		&metadataRaw,
		&usageRaw,
		&model,
		&provider,
		&favorite,
		&errorRaw,
		&toolsRaw,
		&traceID,
		&observationID,
		&clientID,
		&rec.UserID,
		&sessionID,
		&topicID,
		&threadID,
		&parentID,
		&quotaID,
		&agentID,
		&groupID,
		&targetID,
		&messageGroupID,
		&workspaceID,
		&deletedAt,
		&isDeleted,
		&rec.CreatedAt,
		&rec.UpdatedAt,
		&rec.AccessedAt,
	); err != nil {
		return nil, err
	}
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	usage, err := decodeJSONObject(usageRaw)
	if err != nil {
		return nil, err
	}
	editorData, err := decodeJSONValue(editorRaw)
	if err != nil {
		return nil, err
	}
	reasoning, err := decodeJSONValue(reasoningRaw)
	if err != nil {
		return nil, err
	}
	search, err := decodeJSONValue(searchRaw)
	if err != nil {
		return nil, err
	}
	errorValue, err := decodeJSONValue(errorRaw)
	if err != nil {
		return nil, err
	}
	tools, err := decodeJSONValue(toolsRaw)
	if err != nil {
		return nil, err
	}

	rec.Content = nullableString(content)
	rec.EditorData = editorData
	rec.Summary = nullableString(summary)
	rec.Reasoning = reasoning
	rec.Search = search
	rec.Metadata = metadata
	rec.Usage = usage
	rec.Model = nullableString(model)
	rec.Provider = nullableString(provider)
	rec.Favorite = nullableBool(favorite)
	rec.Error = errorValue
	rec.Tools = tools
	rec.TraceID = nullableString(traceID)
	rec.ObservationID = nullableString(observationID)
	rec.ClientID = nullableString(clientID)
	rec.SessionID = nullableString(sessionID)
	rec.TopicID = nullableString(topicID)
	rec.ThreadID = nullableString(threadID)
	rec.ParentID = nullableString(parentID)
	rec.QuotaID = nullableString(quotaID)
	rec.AgentID = nullableString(agentID)
	rec.GroupID = nullableString(groupID)
	rec.TargetID = nullableString(targetID)
	rec.MessageGroupID = nullableString(messageGroupID)
	rec.WorkspaceID = nullableString(workspaceID)
	rec.DeletedAt = nullableTime(deletedAt)
	rec.IsDeleted = nullableBool(isDeleted)
	return &rec, nil
}
