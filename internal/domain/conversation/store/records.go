package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Optional distinguishes an omitted patch field from a provided value,
// including an explicit SQL NULL for pointer, slice and map fields.
type Optional[T any] struct {
	Set   bool
	Value T
}

// SetOptional marks value as provided in a patch.
func SetOptional[T any](value T) Optional[T] {
	return Optional[T]{Set: true, Value: value}
}

// ClearOptional marks a patch field as explicitly provided with SQL NULL.
func ClearOptional[T any]() Optional[T] {
	return Optional[T]{Set: true}
}

// TopicStoreOptions configures a per-request TopicStore.
type TopicStoreOptions struct {
	// UserID is the authenticated caller. Personal-mode reads require
	// user_id = UserID AND workspace_id IS NULL; workspace-mode writes stamp
	// it as the row creator and private/owner visibility is scoped to it.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank. nil or a
	// blank/whitespace-only value selects personal mode, matching
	// normalizeWorkspaceId in packages/database/src/utils/workspace.ts.
	WorkspaceID *string
	// IncludeShareVisitor opts in to agent-share visitor topics
	// (sender_id IS NOT NULL). The baseline TopicModelOptions default is
	// false: every ordinary creator-facing read/write excludes them.
	IncludeShareVisitor bool
	// Clock supplies timestamps written by the store. Nil means time.Now.
	Clock func() time.Time
}

// TopicRecord mirrors one row of public.topics (db/schema.sql:4907-4943).
//
// Every nullable column is represented with a pointer so SQL NULL round-trips
// distinctly from the zero value. Metadata, Cost and Usage are decoded only
// when the stored jsonb value is an object; SQL NULL, JSON null and non-object
// JSON yield a nil map. EditorData is nil for SQL NULL and holds the decoded
// JSON value otherwise. Favorite and IsDeleted keep their three-value NULL
// state; use SoftDeleted to apply the baseline is_deleted IS TRUE predicate.
type TopicRecord struct {
	ID                        string
	SessionID                 *string
	UserID                    string
	Favorite                  *bool
	Title                     *string
	CreatedAt                 time.Time
	UpdatedAt                 time.Time
	ClientID                  *string
	AccessedAt                time.Time
	HistorySummary            *string
	Metadata                  map[string]any
	GroupID                   *string
	Content                   *string
	EditorData                any
	AgentID                   *string
	Trigger                   *string
	Mode                      *string
	Description               *string
	Status                    *string
	CompletedAt               *time.Time
	TotalCost                 *float64
	TotalInputTokens          *int64
	TotalOutputTokens         *int64
	TotalTokens               *int64
	Cost                      map[string]any
	Usage                     map[string]any
	Model                     *string
	Provider                  *string
	SenderID                  *string
	WorkspaceID               *string
	DeletedAt                 *time.Time
	IsDeleted                 *bool
	ProjectID                 *string
	ProjectWorkingDirectoryID *string
	Visibility                *string
}

// SoftDeleted reports whether the row carries is_deleted IS TRUE. SQL NULL and
// false both mean live, matching the baseline notTrashed predicate.
func (r *TopicRecord) SoftDeleted() bool {
	return r != nil && r.IsDeleted != nil && *r.IsDeleted
}

// CreateTopicInput is the writable payload for TopicStore.Create.
//
// UserID, WorkspaceID, ID generation (tpc_<12>), timestamps and the soft-delete
// pair are owned by the store. A nil Favorite writes false (the schema default
// is false); a nil Status writes SQL NULL because public.topics.status has no
// column default, matching TopicModel.create not supplying status on ordinary
// creates.
type CreateTopicInput struct {
	ID                        string
	Title                     *string
	Favorite                  *bool
	SessionID                 *string
	Content                   *string
	EditorData                any
	AgentID                   *string
	GroupID                   *string
	ProjectID                 *string
	ProjectWorkingDirectoryID *string
	ClientID                  *string
	Description               *string
	HistorySummary            *string
	Metadata                  map[string]any
	Trigger                   *string
	Mode                      *string
	Status                    *string
	CompletedAt               *time.Time
	TotalCost                 *float64
	TotalInputTokens          *int64
	TotalOutputTokens         *int64
	TotalTokens               *int64
	Cost                      map[string]any
	Usage                     map[string]any
	Model                     *string
	Provider                  *string
	SenderID                  *string
	Visibility                *string
}

// TopicUpdate is the patch accepted by TopicStore.Update.
//
// Omitted (Set=false) fields stay unchanged. ClearOptional clears a nullable
// field to SQL NULL, including Metadata, EditorData, Cost and Usage.
// UpdatedAt is always advanced to the store clock on Update; caller-supplied
// ownership, workspace, id, created_at, accessed_at and soft-delete columns are
// not patchable here.
type TopicUpdate struct {
	Title                     Optional[*string]
	Favorite                  Optional[*bool]
	SessionID                 Optional[*string]
	Content                   Optional[*string]
	EditorData                Optional[any]
	AgentID                   Optional[*string]
	GroupID                   Optional[*string]
	ProjectID                 Optional[*string]
	ProjectWorkingDirectoryID Optional[*string]
	ClientID                  Optional[*string]
	Description               Optional[*string]
	HistorySummary            Optional[*string]
	Metadata                  Optional[map[string]any]
	Trigger                   Optional[*string]
	Mode                      Optional[*string]
	Status                    Optional[*string]
	CompletedAt               Optional[*time.Time]
	TotalCost                 Optional[*float64]
	TotalInputTokens          Optional[*int64]
	TotalOutputTokens         Optional[*int64]
	TotalTokens               Optional[*int64]
	Cost                      Optional[map[string]any]
	Usage                     Optional[map[string]any]
	Model                     Optional[*string]
	Provider                  Optional[*string]
	SenderID                  Optional[*string]
	Visibility                Optional[*string]
}

// SoftDeleteOptions configures recycle-bin stamps.
type SoftDeleteOptions struct {
	// DeletedAt is shared by every stamped row. Zero uses the store clock.
	DeletedAt time.Time
	// RestrictToCreator limits the sweep to rows created by the store's
	// UserID. In workspace mode the default follows ownership (every visible
	// member's public rows); setting it mirrors baseline
	// SoftDeleteOptions.restrictToCreator.
	RestrictToCreator bool
}

// QueryTopicsParams mirrors the supported subset of QueryTopicParams in
// packages/database/src/models/topic/types.ts and the branch precedence of
// TopicModel.query (list.ts):
//
//	OpenedByTopicID > GroupID > AgentID > ContainerID fallback.
//
// AgentID matches topics.agent_id directly, plus legacy rows via LegacySessionID
// and containerless rows when IsInbox is true. EditingAgentID/EditingGroupID
// only apply inside the AgentID branch. OnlyMine narrows workspace ownership to
// the caller's own rows. Favorite and Statuses are native filter extensions;
// the baseline only sorts favorites and has only ExcludeStatuses as a positive
// status filter (queryTopics has Statuses but a different signature).
//
// ContainerID follows baseline matchContainer: nil, or a pointer to an empty
// string, matches topics with session_id IS NULL AND group_id IS NULL; a
// non-empty value matches session_id = value OR group_id = value.
type QueryTopicsParams struct {
	OpenedByTopicID *string
	// OpenedByAgentIDs nil means "not provided". A non-nil slice filters to
	// children whose agent_id IS NULL or is in the slice (an empty non-nil
	// slice keeps only agent_id IS NULL), matching the baseline truthiness.
	OpenedByAgentIDs []string
	AgentID          *string
	GroupID          *string
	ContainerID      *string
	EditingAgentID   *string
	EditingGroupID   *string
	IsInbox          bool
	LegacySessionID  *string
	OnlyMine         bool
	Favorite         *bool
	Statuses         []string
	ExcludeStatuses  []string
	Triggers         []string
	IncludeTriggers  []string
	ExcludeTriggers  []string
	// SortBy is "updatedAt" (default, favorites first then updated_at DESC)
	// or "status" (favorites first then baseline status priority, then
	// updated_at DESC). Other values return ErrInvalidInput.
	SortBy string
	// Current is the zero-based page index (default 0). PageSize defaults to
	// 9999 when zero; negative values return ErrInvalidInput. The baseline
	// tRPC schema caps PageSize at 100; that cap belongs to the API layer.
	Current  int
	PageSize int
}

// QueryTopicsResult mirrors the `{ items, total }` result of
// TopicModel.query. Items use the full row projection (including fields the
// baseline slim list projection omits) and Total counts all matching rows
// before LIMIT/OFFSET.
type QueryTopicsResult struct {
	Items []*TopicRecord
	Total int64
}

const (
	// DefaultQueryPageSize mirrors the baseline pageSize default in
	// TopicModel.query (list.ts).
	DefaultQueryPageSize = 9999
)

// topicColumns is the full public.topics projection in db/schema.sql column
// order. numeric total_cost is cast to double precision so database/sql can
// scan it into a float64 pointer; project_working_directory_id (uuid) is
// rendered as text for the same reason.
const topicColumns = `id, session_id, user_id, favorite, title, created_at,
	updated_at, client_id, accessed_at, history_summary, metadata, group_id,
	content, editor_data, agent_id, trigger, mode, description, status,
	completed_at, total_cost::double precision AS total_cost,
	total_input_tokens, total_output_tokens, total_tokens, cost, usage, model,
	provider, sender_id, workspace_id, deleted_at, is_deleted, project_id,
	project_working_directory_id::text AS project_working_directory_id, visibility`

type rowScanner interface {
	Scan(dest ...any) error
}

func nullableString(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	v := value.String
	return &v
}

func nullableBool(value sql.NullBool) *bool {
	if !value.Valid {
		return nil
	}
	v := value.Bool
	return &v
}

func nullableTime(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	v := value.Time
	return &v
}

func nullableFloat(value sql.NullFloat64) *float64 {
	if !value.Valid {
		return nil
	}
	v := value.Float64
	return &v
}

func nullableInt(value sql.NullInt64) *int64 {
	if !value.Valid {
		return nil
	}
	v := value.Int64
	return &v
}

func nullableStringArg(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableBoolArg(value *bool) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableTimeArg(value *time.Time) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableFloatArg(value *float64) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableIntArg(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}

func encodeJSONObjectArg(value map[string]any) (any, error) {
	if value == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode json object: %w", err)
	}
	return string(encoded), nil
}

func encodeJSONValueArg(value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode json value: %w", err)
	}
	return string(encoded), nil
}

func decodeJSONObject(raw []byte) (map[string]any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, fmt.Errorf("decode json object: %w", err)
	}
	object, _ := value.(map[string]any)
	return object, nil
}

func decodeJSONValue(raw []byte) (any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, fmt.Errorf("decode json value: %w", err)
	}
	return value, nil
}

func scanTopic(row rowScanner) (*TopicRecord, error) {
	var (
		rec              TopicRecord
		sessionID        sql.NullString
		favorite         sql.NullBool
		title            sql.NullString
		clientID         sql.NullString
		historySummary   sql.NullString
		metadataRaw      []byte
		groupID          sql.NullString
		content          sql.NullString
		editorDataRaw    []byte
		agentID          sql.NullString
		trigger          sql.NullString
		mode             sql.NullString
		description      sql.NullString
		status           sql.NullString
		completedAt      sql.NullTime
		totalCost        sql.NullFloat64
		totalInputTokens sql.NullInt64
		totalOutputTok   sql.NullInt64
		totalTokens      sql.NullInt64
		costRaw          []byte
		usageRaw         []byte
		model            sql.NullString
		provider         sql.NullString
		senderID         sql.NullString
		workspaceID      sql.NullString
		deletedAt        sql.NullTime
		isDeleted        sql.NullBool
		projectID        sql.NullString
		projectDirectory sql.NullString
		visibility       sql.NullString
	)
	if err := row.Scan(
		&rec.ID,
		&sessionID,
		&rec.UserID,
		&favorite,
		&title,
		&rec.CreatedAt,
		&rec.UpdatedAt,
		&clientID,
		&rec.AccessedAt,
		&historySummary,
		&metadataRaw,
		&groupID,
		&content,
		&editorDataRaw,
		&agentID,
		&trigger,
		&mode,
		&description,
		&status,
		&completedAt,
		&totalCost,
		&totalInputTokens,
		&totalOutputTok,
		&totalTokens,
		&costRaw,
		&usageRaw,
		&model,
		&provider,
		&senderID,
		&workspaceID,
		&deletedAt,
		&isDeleted,
		&projectID,
		&projectDirectory,
		&visibility,
	); err != nil {
		return nil, err
	}
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	editorData, err := decodeJSONValue(editorDataRaw)
	if err != nil {
		return nil, err
	}
	cost, err := decodeJSONObject(costRaw)
	if err != nil {
		return nil, err
	}
	usage, err := decodeJSONObject(usageRaw)
	if err != nil {
		return nil, err
	}

	rec.SessionID = nullableString(sessionID)
	rec.Favorite = nullableBool(favorite)
	rec.Title = nullableString(title)
	rec.ClientID = nullableString(clientID)
	rec.HistorySummary = nullableString(historySummary)
	rec.Metadata = metadata
	rec.GroupID = nullableString(groupID)
	rec.Content = nullableString(content)
	rec.EditorData = editorData
	rec.AgentID = nullableString(agentID)
	rec.Trigger = nullableString(trigger)
	rec.Mode = nullableString(mode)
	rec.Description = nullableString(description)
	rec.Status = nullableString(status)
	rec.CompletedAt = nullableTime(completedAt)
	rec.TotalCost = nullableFloat(totalCost)
	rec.TotalInputTokens = nullableInt(totalInputTokens)
	rec.TotalOutputTokens = nullableInt(totalOutputTok)
	rec.TotalTokens = nullableInt(totalTokens)
	rec.Cost = cost
	rec.Usage = usage
	rec.Model = nullableString(model)
	rec.Provider = nullableString(provider)
	rec.SenderID = nullableString(senderID)
	rec.WorkspaceID = nullableString(workspaceID)
	rec.DeletedAt = nullableTime(deletedAt)
	rec.IsDeleted = nullableBool(isDeleted)
	rec.ProjectID = nullableString(projectID)
	rec.ProjectWorkingDirectoryID = nullableString(projectDirectory)
	rec.Visibility = nullableString(visibility)
	return &rec, nil
}

// normalizeWorkspaceID mirrors normalizeWorkspaceId in
// packages/database/src/utils/workspace.ts: trim and treat blank as personal.
func normalizeWorkspaceID(workspaceID *string) string {
	if workspaceID == nil {
		return ""
	}
	return strings.TrimSpace(*workspaceID)
}

func trimOptionalString(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func nonBlank(value *string) bool {
	return value != nil && strings.TrimSpace(*value) != ""
}
