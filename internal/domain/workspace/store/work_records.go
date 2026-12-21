package store

import (
	"database/sql"
	"time"
)

const workColumns = `id, type, current_version_id::text, resource_type,
	resource_id, title, description, identifier, status, url, tool_name,
	tool_identifier, origin_topic_id, origin_thread_id, origin_agent_id,
	user_id, workspace_id, visibility, metadata, created_at, updated_at,
	deleted_at, is_deleted`

const workColumnsAliased = `w.id, w.type, w.current_version_id::text,
	w.resource_type, w.resource_id, w.title, w.description, w.identifier,
	w.status, w.url, w.tool_name, w.tool_identifier, w.origin_topic_id,
	w.origin_thread_id, w.origin_agent_id, w.user_id, w.workspace_id,
	w.visibility, w.metadata, w.created_at, w.updated_at, w.deleted_at,
	w.is_deleted`

const workVersionColumns = `id::text, work_id, version, title, description,
	content, identifier, status, url, change_type, tool_name, tool_identifier,
	topic_id, thread_id, message_id, root_operation_id, tool_call_id, agent_id,
	metadata, cumulative_cost::text, cumulative_usage, created_at`

const workVersionColumnsAliased = `v.id::text, v.work_id, v.version, v.title,
	v.description, v.content, v.identifier, v.status, v.url, v.change_type,
	v.tool_name, v.tool_identifier, v.topic_id, v.thread_id, v.message_id,
	v.root_operation_id, v.tool_call_id, v.agent_id, v.metadata,
	v.cumulative_cost::text, v.cumulative_usage, v.created_at`

const projectWorkColumns = `id::text, project_id, work_id, added_by_user_id,
	workspace_id, sort_order, accessed_at, created_at, updated_at`

const projectWorkColumnsAliased = `pw.id::text, pw.project_id, pw.work_id,
	pw.added_by_user_id, pw.workspace_id, pw.sort_order, pw.accessed_at,
	pw.created_at, pw.updated_at`

const projectKnowledgeBaseColumns = `id::text, project_id, knowledge_base_id,
	added_by_user_id, workspace_id, enabled, sort_order, accessed_at,
	created_at, updated_at`

const projectKnowledgeBaseColumnsAliased = `pkb.id::text, pkb.project_id,
	pkb.knowledge_base_id, pkb.added_by_user_id, pkb.workspace_id, pkb.enabled,
	pkb.sort_order, pkb.accessed_at, pkb.created_at, pkb.updated_at`

// WorkStoreOptions configures a per-request WorkStore.
type WorkStoreOptions struct {
	// UserID is the authenticated caller. Workspace reads require an active
	// member and writes a non-viewer editor; personal mode isolates rows by
	// user_id.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank; nil or a
	// blank value selects personal mode (workspace_id IS NULL).
	WorkspaceID *string
	// Clock supplies timestamps written by the store. Nil means time.Now.
	Clock func() time.Time
}

// WorkRecord mirrors one row of public.works. Nullable columns use pointers;
// metadata decodes the JSONB object.
type WorkRecord struct {
	ID               string
	Type             string
	CurrentVersionID *string
	ResourceType     string
	ResourceID       *string
	Title            *string
	Description      *string
	Identifier       *string
	Status           *string
	URL              *string
	ToolName         string
	ToolIdentifier   string
	OriginTopicID    *string
	OriginThreadID   *string
	OriginAgentID    *string
	UserID           string
	WorkspaceID      *string
	Visibility       string
	Metadata         map[string]any
	CreatedAt        time.Time
	UpdatedAt        time.Time
	DeletedAt        *time.Time
	IsDeleted        *bool
}

// CreateWorkInput is the payload accepted by WorkStore.Create.
type CreateWorkInput struct {
	ID             string
	Type           string
	ResourceType   string
	ResourceID     *string
	Title          *string
	Description    *string
	Identifier     *string
	Status         *string
	URL            *string
	ToolName       string
	ToolIdentifier string
	OriginTopicID  *string
	OriginThreadID *string
	OriginAgentID  *string
	Visibility     string
	Metadata       map[string]any
}

// WorkUpdate is the partial patch accepted by WorkStore.Update. Omitted
// fields stay unchanged; ClearOptional clears nullable columns to SQL NULL.
type WorkUpdate struct {
	Title       Optional[*string]
	Description Optional[*string]
	Identifier  Optional[*string]
	Status      Optional[*string]
	URL         Optional[*string]
	Visibility  Optional[string]
	Metadata    Optional[map[string]any]
}

// WorkListParams carries the filters and keyset page controls accepted by
// WorkStore.List.
type WorkListParams struct {
	Type                   *string
	ResourceType           *string
	Visibility             *string
	Status                 *string
	OriginTopicID          *string
	OriginAgentID          *string
	Search                 string
	Limit                  int32
	Cursor                 string
	IncludeFileWorks       bool
	IncludeArtboardWorks   bool
	IncludeLiveReportWorks bool
}

// WorkListPage is one keyset page of visible live Works.
type WorkListPage struct {
	Items      []WorkRecord
	NextCursor string
}

// WorkVersionRecord mirrors one row of public.work_versions.
type WorkVersionRecord struct {
	ID              string
	WorkID          string
	Version         int32
	Title           *string
	Description     *string
	Content         *string
	Identifier      *string
	Status          *string
	URL             *string
	ChangeType      string
	ToolName        string
	ToolIdentifier  string
	TopicID         *string
	ThreadID        *string
	MessageID       *string
	RootOperationID *string
	ToolCallID      *string
	AgentID         *string
	Metadata        map[string]any
	CumulativeCost  *string
	CumulativeUsage map[string]any
	CreatedAt       time.Time
}

// CreateWorkVersionInput is the payload accepted by
// WorkStore.CreateVersion.
type CreateWorkVersionInput struct {
	WorkID          string
	Title           *string
	Description     *string
	Content         *string
	Identifier      *string
	Status          *string
	URL             *string
	ChangeType      string
	ToolName        string
	ToolIdentifier  string
	TopicID         *string
	ThreadID        *string
	MessageID       *string
	RootOperationID *string
	ToolCallID      *string
	AgentID         *string
	Metadata        map[string]any
	CumulativeCost  *string
	CumulativeUsage map[string]any
}

// CreateWorkVersionResult reports the immutable version, the Work with its
// refreshed current projection, and whether a new row was inserted (false for
// a tool_call_id dedupe hit).
type CreateWorkVersionResult struct {
	Version *WorkVersionRecord
	Work    *WorkRecord
	Created bool
}

// PublishWorkVersionResult reports the Work after its current projection was
// switched to the published version.
type PublishWorkVersionResult struct {
	Work    *WorkRecord
	Version *WorkVersionRecord
}

// ProjectWorkStoreOptions configures a per-request ProjectWorkStore.
type ProjectWorkStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// ProjectWorkRecord mirrors one public.project_works row. Work is populated
// for list/add/update responses when the joined Work is visible in scope.
type ProjectWorkRecord struct {
	ID            string
	ProjectID     string
	WorkID        string
	AddedByUserID *string
	WorkspaceID   *string
	SortOrder     int32
	AccessedAt    time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
	Work          *WorkRecord
}

// AddProjectWorkInput is the payload accepted by ProjectWorkStore.Add. Empty
// ID generates a UUID; nil SortOrder defaults to 0.
type AddProjectWorkInput struct {
	ID        string
	ProjectID string
	WorkID    string
	SortOrder *int32
}

// UpdateProjectWorkInput is the patch accepted by ProjectWorkStore.Update.
type UpdateProjectWorkInput struct {
	SortOrder Optional[int32]
}

// ProjectKnowledgeBaseStoreOptions configures a per-request
// ProjectKnowledgeBaseStore.
type ProjectKnowledgeBaseStoreOptions struct {
	UserID      string
	WorkspaceID *string
	Clock       func() time.Time
}

// ProjectKnowledgeBaseRecord mirrors one public.project_knowledge_bases row.
type ProjectKnowledgeBaseRecord struct {
	ID              string
	ProjectID       string
	KnowledgeBaseID string
	AddedByUserID   *string
	WorkspaceID     *string
	Enabled         bool
	SortOrder       int32
	AccessedAt      time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// AddProjectKnowledgeBaseInput is the payload accepted by
// ProjectKnowledgeBaseStore.Add. Empty ID generates a UUID; nil Enabled
// defaults to true and nil SortOrder to 0.
type AddProjectKnowledgeBaseInput struct {
	ID              string
	ProjectID       string
	KnowledgeBaseID string
	Enabled         *bool
	SortOrder       *int32
}

// UpdateProjectKnowledgeBaseInput is the patch accepted by
// ProjectKnowledgeBaseStore.Update.
type UpdateProjectKnowledgeBaseInput struct {
	Enabled   Optional[bool]
	SortOrder Optional[int32]
}

type workScanState struct {
	rec              WorkRecord
	currentVersionID sql.NullString
	resourceID       sql.NullString
	title            sql.NullString
	description      sql.NullString
	identifier       sql.NullString
	status           sql.NullString
	url              sql.NullString
	originTopicID    sql.NullString
	originThreadID   sql.NullString
	originAgentID    sql.NullString
	workspaceID      sql.NullString
	metadataRaw      []byte
	deletedAt        sql.NullTime
	isDeleted        sql.NullBool
}

func newWorkScanState() *workScanState {
	return &workScanState{}
}

func (st *workScanState) dest() []any {
	return []any{
		&st.rec.ID,
		&st.rec.Type,
		&st.currentVersionID,
		&st.rec.ResourceType,
		&st.resourceID,
		&st.title,
		&st.description,
		&st.identifier,
		&st.status,
		&st.url,
		&st.rec.ToolName,
		&st.rec.ToolIdentifier,
		&st.originTopicID,
		&st.originThreadID,
		&st.originAgentID,
		&st.rec.UserID,
		&st.workspaceID,
		&st.rec.Visibility,
		&st.metadataRaw,
		&st.rec.CreatedAt,
		&st.rec.UpdatedAt,
		&st.deletedAt,
		&st.isDeleted,
	}
}

func (st *workScanState) record() (*WorkRecord, error) {
	metadata, err := decodeJSONObject(st.metadataRaw)
	if err != nil {
		return nil, err
	}
	st.rec.CurrentVersionID = nullableString(st.currentVersionID)
	st.rec.ResourceID = nullableString(st.resourceID)
	st.rec.Title = nullableString(st.title)
	st.rec.Description = nullableString(st.description)
	st.rec.Identifier = nullableString(st.identifier)
	st.rec.Status = nullableString(st.status)
	st.rec.URL = nullableString(st.url)
	st.rec.OriginTopicID = nullableString(st.originTopicID)
	st.rec.OriginThreadID = nullableString(st.originThreadID)
	st.rec.OriginAgentID = nullableString(st.originAgentID)
	st.rec.WorkspaceID = nullableString(st.workspaceID)
	st.rec.Metadata = metadata
	st.rec.DeletedAt = nullableTime(st.deletedAt)
	st.rec.IsDeleted = nullableBool(st.isDeleted)
	return &st.rec, nil
}

func scanWork(row rowScanner) (*WorkRecord, error) {
	state := newWorkScanState()
	if err := row.Scan(state.dest()...); err != nil {
		return nil, err
	}
	return state.record()
}

type workVersionScanState struct {
	rec             WorkVersionRecord
	title           sql.NullString
	description     sql.NullString
	content         sql.NullString
	identifier      sql.NullString
	status          sql.NullString
	url             sql.NullString
	topicID         sql.NullString
	threadID        sql.NullString
	messageID       sql.NullString
	rootOperationID sql.NullString
	toolCallID      sql.NullString
	agentID         sql.NullString
	metadataRaw     []byte
	cumulativeCost  sql.NullString
	usageRaw        []byte
}

func newWorkVersionScanState() *workVersionScanState {
	return &workVersionScanState{}
}

func (st *workVersionScanState) dest() []any {
	return []any{
		&st.rec.ID,
		&st.rec.WorkID,
		&st.rec.Version,
		&st.title,
		&st.description,
		&st.content,
		&st.identifier,
		&st.status,
		&st.url,
		&st.rec.ChangeType,
		&st.rec.ToolName,
		&st.rec.ToolIdentifier,
		&st.topicID,
		&st.threadID,
		&st.messageID,
		&st.rootOperationID,
		&st.toolCallID,
		&st.agentID,
		&st.metadataRaw,
		&st.cumulativeCost,
		&st.usageRaw,
		&st.rec.CreatedAt,
	}
}

func (st *workVersionScanState) record() (*WorkVersionRecord, error) {
	metadata, err := decodeJSONObject(st.metadataRaw)
	if err != nil {
		return nil, err
	}
	usage, err := decodeJSONObject(st.usageRaw)
	if err != nil {
		return nil, err
	}
	st.rec.Title = nullableString(st.title)
	st.rec.Description = nullableString(st.description)
	st.rec.Content = nullableString(st.content)
	st.rec.Identifier = nullableString(st.identifier)
	st.rec.Status = nullableString(st.status)
	st.rec.URL = nullableString(st.url)
	st.rec.TopicID = nullableString(st.topicID)
	st.rec.ThreadID = nullableString(st.threadID)
	st.rec.MessageID = nullableString(st.messageID)
	st.rec.RootOperationID = nullableString(st.rootOperationID)
	st.rec.ToolCallID = nullableString(st.toolCallID)
	st.rec.AgentID = nullableString(st.agentID)
	st.rec.Metadata = metadata
	st.rec.CumulativeCost = nullableString(st.cumulativeCost)
	st.rec.CumulativeUsage = usage
	return &st.rec, nil
}

func scanWorkVersion(row rowScanner) (*WorkVersionRecord, error) {
	state := newWorkVersionScanState()
	if err := row.Scan(state.dest()...); err != nil {
		return nil, err
	}
	return state.record()
}

func scanProjectWork(row rowScanner) (*ProjectWorkRecord, error) {
	var (
		rec           ProjectWorkRecord
		addedByUserID sql.NullString
		workspaceID   sql.NullString
	)
	if err := row.Scan(
		&rec.ID,
		&rec.ProjectID,
		&rec.WorkID,
		&addedByUserID,
		&workspaceID,
		&rec.SortOrder,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.AddedByUserID = nullableString(addedByUserID)
	rec.WorkspaceID = nullableString(workspaceID)
	return &rec, nil
}

func scanProjectWorkWithWork(row rowScanner) (*ProjectWorkRecord, error) {
	var (
		rec           ProjectWorkRecord
		addedByUserID sql.NullString
		workspaceID   sql.NullString
	)
	workState := newWorkScanState()
	dest := []any{
		&rec.ID,
		&rec.ProjectID,
		&rec.WorkID,
		&addedByUserID,
		&workspaceID,
		&rec.SortOrder,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	}
	dest = append(dest, workState.dest()...)
	if err := row.Scan(dest...); err != nil {
		return nil, err
	}
	rec.AddedByUserID = nullableString(addedByUserID)
	rec.WorkspaceID = nullableString(workspaceID)
	work, err := workState.record()
	if err != nil {
		return nil, err
	}
	rec.Work = work
	return &rec, nil
}

func scanProjectKnowledgeBase(row rowScanner) (*ProjectKnowledgeBaseRecord, error) {
	var (
		rec           ProjectKnowledgeBaseRecord
		addedByUserID sql.NullString
		workspaceID   sql.NullString
	)
	if err := row.Scan(
		&rec.ID,
		&rec.ProjectID,
		&rec.KnowledgeBaseID,
		&addedByUserID,
		&workspaceID,
		&rec.Enabled,
		&rec.SortOrder,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.AddedByUserID = nullableString(addedByUserID)
	rec.WorkspaceID = nullableString(workspaceID)
	return &rec, nil
}
