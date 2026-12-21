package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const taskColumns = `id, identifier, seq, created_by_user_id, created_by_agent_id,
	assignee_user_id, assignee_agent_id, parent_task_id, name, description,
	instruction, status, priority, sort_order, heartbeat_interval,
	heartbeat_timeout, last_heartbeat_at, schedule_pattern, schedule_timezone,
	total_topics, max_topics, current_topic_id, context, config, error,
	started_at, completed_at, accessed_at, created_at, updated_at,
	automation_mode, editor_data, workspace_id, visibility, project_id,
	deleted_at, is_deleted, archived_at`

// TaskStoreOptions configures a per-request TaskStore.
type TaskStoreOptions struct {
	// UserID is the authenticated actor. Reads require an active workspace
	// member (or only the user's own rows in personal mode); writes require an
	// active owner/admin/member and reject viewers.
	UserID string
	// WorkspaceID selects workspace mode when non-empty and personal mode
	// when nil or blank. It is the actor's verified workspace scope.
	WorkspaceID *string
	// Clock supplies timestamps written by the store. Nil means time.Now.
	Clock func() time.Time
}

// TaskRecord mirrors one row of public.tasks. Nullable columns use pointers;
// context and config decode JSON objects, while editorData decodes any JSON.
type TaskRecord struct {
	ID                string
	Identifier        string
	Seq               int32
	CreatedByUserID   string
	CreatedByAgentID  *string
	AssigneeUserID    *string
	AssigneeAgentID   *string
	ParentTaskID      *string
	Name              *string
	Description       *string
	Instruction       string
	Status            string
	Priority          *int32
	SortOrder         *int32
	HeartbeatInterval *int32
	HeartbeatTimeout  *int32
	LastHeartbeatAt   *time.Time
	SchedulePattern   *string
	ScheduleTimezone  *string
	TotalTopics       *int32
	MaxTopics         *int32
	CurrentTopicID    *string
	Context           map[string]any
	Config            map[string]any
	Error             *string
	StartedAt         *time.Time
	CompletedAt       *time.Time
	AccessedAt        time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
	AutomationMode    *string
	EditorData        any
	WorkspaceID       *string
	Visibility        string
	ProjectID         *string
	DeletedAt         *time.Time
	IsDeleted         *bool
	ArchivedAt        *time.Time
}

// CreateTaskInput is the create payload accepted by TaskStore.Create. ID and
// timestamps are server-owned; an explicit ID is supported for internal
// callers/tests while API requests always generate one.
type CreateTaskInput struct {
	ID                string
	CreatedByAgentID  *string
	AssigneeUserID    *string
	AssigneeAgentID   *string
	ParentTaskID      *string
	Name              *string
	Description       *string
	Instruction       string
	Status            string
	Priority          *int32
	SortOrder         *int32
	HeartbeatInterval *int32
	HeartbeatTimeout  *int32
	SchedulePattern   *string
	ScheduleTimezone  *string
	MaxTopics         *int32
	Context           map[string]any
	Config            map[string]any
	EditorData        any
	Visibility        string
	AutomationMode    *string
	ProjectID         *string
}

// TaskUpdate is the partial patch accepted by TaskStore.Update. Omitted
// fields stay unchanged; ClearOptional clears nullable columns to SQL NULL.
type TaskUpdate struct {
	CreatedByAgentID  Optional[*string]
	AssigneeUserID    Optional[*string]
	AssigneeAgentID   Optional[*string]
	ParentTaskID      Optional[*string]
	Name              Optional[*string]
	Description       Optional[*string]
	Instruction       Optional[string]
	Status            Optional[string]
	Priority          Optional[*int32]
	SortOrder         Optional[*int32]
	HeartbeatInterval Optional[*int32]
	HeartbeatTimeout  Optional[*int32]
	SchedulePattern   Optional[*string]
	ScheduleTimezone  Optional[*string]
	MaxTopics         Optional[*int32]
	CurrentTopicID    Optional[*string]
	Context           Optional[map[string]any]
	Config            Optional[map[string]any]
	Error             Optional[*string]
	StartedAt         Optional[*time.Time]
	CompletedAt       Optional[*time.Time]
	AutomationMode    Optional[*string]
	EditorData        Optional[any]
	Visibility        Optional[string]
	ProjectID         Optional[*string]
}

// TaskListParams carries the ownership-scoped filters and pagination accepted
// by TaskStore.List.
type TaskListParams struct {
	Statuses        []string
	Priorities      []int32
	ProjectID       *string
	ParentTaskID    Optional[*string]
	AssigneeUserID  *string
	AssigneeAgentID *string
	CreatedByUserID *string
	Visibility      *string
	IncludeArchived bool
	Automated       *bool
	Search          string
	CreatedAfter    *time.Time
	CreatedBefore   *time.Time
	UpdatedAfter    *time.Time
	UpdatedBefore   *time.Time
	Limit           int
	Offset          int
	OrderBy         string
}

// TaskListResult is one task page plus the filtered total.
type TaskListResult struct {
	Items []*TaskRecord
	Total int64
}

func nullableInt32(value sql.NullInt32) *int32 {
	if !value.Valid {
		return nil
	}
	v := value.Int32
	return &v
}

func nullableBool(value sql.NullBool) *bool {
	if !value.Valid {
		return nil
	}
	v := value.Bool
	return &v
}

func int32Arg(value *int32) any {
	if value == nil {
		return nil
	}
	return *value
}

func encodeJSONValue(value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("marshal json value: %w", err)
	}
	return string(encoded), nil
}

func decodeJSONValue(raw []byte) (any, error) {
	if len(raw) == 0 || strings.TrimSpace(string(raw)) == "null" {
		return nil, nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, fmt.Errorf("unmarshal json value: %w", err)
	}
	return value, nil
}

func scanTask(row rowScanner) (*TaskRecord, error) {
	var (
		rec               TaskRecord
		createdByAgentID  sql.NullString
		assigneeUserID    sql.NullString
		assigneeAgentID   sql.NullString
		parentTaskID      sql.NullString
		name              sql.NullString
		description       sql.NullString
		priority          sql.NullInt32
		sortOrder         sql.NullInt32
		heartbeatInterval sql.NullInt32
		heartbeatTimeout  sql.NullInt32
		lastHeartbeatAt   sql.NullTime
		schedulePattern   sql.NullString
		scheduleTimezone  sql.NullString
		totalTopics       sql.NullInt32
		maxTopics         sql.NullInt32
		currentTopicID    sql.NullString
		contextRaw        []byte
		configRaw         []byte
		errorRaw          sql.NullString
		startedAt         sql.NullTime
		completedAt       sql.NullTime
		automationMode    sql.NullString
		editorDataRaw     []byte
		workspaceID       sql.NullString
		projectID         sql.NullString
		deletedAt         sql.NullTime
		isDeleted         sql.NullBool
		archivedAt        sql.NullTime
	)
	if err := row.Scan(
		&rec.ID,
		&rec.Identifier,
		&rec.Seq,
		&rec.CreatedByUserID,
		&createdByAgentID,
		&assigneeUserID,
		&assigneeAgentID,
		&parentTaskID,
		&name,
		&description,
		&rec.Instruction,
		&rec.Status,
		&priority,
		&sortOrder,
		&heartbeatInterval,
		&heartbeatTimeout,
		&lastHeartbeatAt,
		&schedulePattern,
		&scheduleTimezone,
		&totalTopics,
		&maxTopics,
		&currentTopicID,
		&contextRaw,
		&configRaw,
		&errorRaw,
		&startedAt,
		&completedAt,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
		&automationMode,
		&editorDataRaw,
		&workspaceID,
		&rec.Visibility,
		&projectID,
		&deletedAt,
		&isDeleted,
		&archivedAt,
	); err != nil {
		return nil, err
	}
	contextValue, err := decodeJSONObject(contextRaw)
	if err != nil {
		return nil, err
	}
	configValue, err := decodeJSONObject(configRaw)
	if err != nil {
		return nil, err
	}
	editorData, err := decodeJSONValue(editorDataRaw)
	if err != nil {
		return nil, err
	}
	rec.CreatedByAgentID = nullableString(createdByAgentID)
	rec.AssigneeUserID = nullableString(assigneeUserID)
	rec.AssigneeAgentID = nullableString(assigneeAgentID)
	rec.ParentTaskID = nullableString(parentTaskID)
	rec.Name = nullableString(name)
	rec.Description = nullableString(description)
	rec.Priority = nullableInt32(priority)
	rec.SortOrder = nullableInt32(sortOrder)
	rec.HeartbeatInterval = nullableInt32(heartbeatInterval)
	rec.HeartbeatTimeout = nullableInt32(heartbeatTimeout)
	rec.LastHeartbeatAt = nullableTime(lastHeartbeatAt)
	rec.SchedulePattern = nullableString(schedulePattern)
	rec.ScheduleTimezone = nullableString(scheduleTimezone)
	rec.TotalTopics = nullableInt32(totalTopics)
	rec.MaxTopics = nullableInt32(maxTopics)
	rec.CurrentTopicID = nullableString(currentTopicID)
	rec.Context = contextValue
	rec.Config = configValue
	rec.Error = nullableString(errorRaw)
	rec.StartedAt = nullableTime(startedAt)
	rec.CompletedAt = nullableTime(completedAt)
	rec.AutomationMode = nullableString(automationMode)
	rec.EditorData = editorData
	rec.WorkspaceID = nullableString(workspaceID)
	rec.ProjectID = nullableString(projectID)
	rec.DeletedAt = nullableTime(deletedAt)
	rec.IsDeleted = nullableBool(isDeleted)
	rec.ArchivedAt = nullableTime(archivedAt)
	return &rec, nil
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

func trimOptionalStringValue(value string) *string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}
