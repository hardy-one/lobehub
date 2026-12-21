package store

import (
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

// MaxParentWalkDepth mirrors MAX_DOCUMENT_PARENT_WALK_DEPTH in
// packages/database/src/models/document.ts. A node counts as depth 1, so the
// walk reaches at most 511 parent hops.
const MaxParentWalkDepth = 512

// DocumentFolderFileType mirrors DOCUMENT_FOLDER_TYPE in
// packages/database/src/schemas/file.ts:37.
const DocumentFolderFileType = "custom/folder"

// CustomDocumentFileType mirrors CUSTOM_DOCUMENT_FILE_TYPE in @lobechat/const,
// the file type used by notFileBackedPlaceholder in the baseline.
const CustomDocumentFileType = "custom/document"

// CallerAgentVisibility mirrors the callerAgentVisibility option of
// buildWorkspaceWhere. Only "public" tightens workspace reads; empty,
// "private" and any other value use the standard member filter.
type CallerAgentVisibility string

const (
	// CallerAgentVisibilityPrivate leaves the standard workspace filter in
	// place: public rows plus the caller's own private rows.
	CallerAgentVisibilityPrivate CallerAgentVisibility = "private"
	// CallerAgentVisibilityPublic hides creator-private rows from a
	// workspace-shared agent.
	CallerAgentVisibilityPublic CallerAgentVisibility = "public"
)

// DocumentStoreOptions configures a per-request DocumentStore.
type DocumentStoreOptions struct {
	// UserID is the authenticated caller. It is always required for personal
	// reads and for seeing the caller's own private rows in workspace mode.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank. nil or a
	// blank/whitespace-only value selects personal mode, matching
	// normalizeWorkspaceId in packages/database/src/utils/workspace.ts.
	WorkspaceID *string
	// CallerAgentVisibility mirrors buildWorkspaceWhere. "public" excludes
	// creator-private rows in workspace mode; empty, "private" or any other
	// value uses the standard filter.
	CallerAgentVisibility CallerAgentVisibility
	// IncludeTrashed skips the is_deleted IS NOT TRUE filter. It is intended
	// for recycle-bin and internal test reads only; the default is false.
	IncludeTrashed bool
	// DocumentAccessScope selects the agent-share provenance boundary. The
	// zero value is ordinary ({type: "ordinary"}): documents carrying an
	// agentShare metadata key (or backed by an agentShare file) are excluded.
	// An agentShare scope matches metadata.agentShare shareId/topicId/
	// visitorUserId instead, mirroring DocumentModel.readScope. Invalid scope
	// shapes make store operations fail with core.ErrInvalidDocumentAccessScope.
	DocumentAccessScope core.DocumentAccessScope
}

// Optional is a patch field that distinguishes "not provided" from a provided
// value, including an explicit SQL NULL for pointer, slice and map fields.
type Optional[T any] struct {
	Set   bool
	Value T
}

// SetOptional marks value as provided in a patch.
func SetOptional[T any](value T) Optional[T] {
	return Optional[T]{Set: true, Value: value}
}

// ClearOptional marks a patch field as explicitly provided with its zero value
// (SQL NULL for pointer, slice and map fields).
func ClearOptional[T any]() Optional[T] {
	return Optional[T]{Set: true}
}

// SetOptionalAny marks an arbitrary JSON value (editor_data, pages) as
// provided without requiring callers to spell out the generic argument.
func SetOptionalAny(value any) Optional[any] {
	return Optional[any]{Set: true, Value: value}
}

// ClearOptionalAny marks an arbitrary JSON field as explicitly provided with
// SQL NULL.
func ClearOptionalAny() Optional[any] {
	return Optional[any]{Set: true}
}

// CreateDocumentRecord is the writable payload for DocumentStore.Create.
//
// UserID and WorkspaceID are always taken from the store options, mirroring
// buildWorkspacePayload in packages/database/src/utils/workspace.ts. A
// visibility that is not supplied stores the schema default 'public'; personal
// mode stores the value but ignores visibility in reads, matching the
// baseline.
type CreateDocumentRecord struct {
	// ID is generated as docs_<16> when empty, matching
	// idGenerator('documents', 16) in the baseline.
	ID string
	// Slug is generated when unset. Set with a nil value stores SQL NULL;
	// Set with a pointer stores that slug.
	Slug             Optional[*string]
	KnowledgeBaseID  *string
	ParentID         *string
	FileID           *string
	FileType         string
	Visibility       *string
	Title            *string
	Description      *string
	Content          *string
	Filename         *string
	Source           string
	SourceType       string
	ClientID         *string
	CreatedByAgentID *string
	Metadata         map[string]any
	EditorData       any
	Pages            any
	TotalCharCount   int
	TotalLineCount   int
	AccessedAt       *time.Time
	CreatedAt        *time.Time
	UpdatedAt        *time.Time
	IsDeleted        *bool
	DeletedAt        *time.Time
}

// DocumentUpdate is the patch accepted by DocumentStore.Update.
//
// Visibility and UpdatedAt are accepted for parity with the baseline
// Partial<DocumentItem> signature but are always ignored: visibility can only
// change through the dedicated visibility path, and updated_at is always set
// to nextDocumentUpdatedAt(). Ownership columns (id, user_id, workspace_id)
// and created_at/accessed_at are intentionally not patchable.
type DocumentUpdate struct {
	KnowledgeBaseID  Optional[*string]
	ParentID         Optional[*string]
	FileID           Optional[*string]
	FileType         Optional[string]
	Title            Optional[*string]
	Description      Optional[*string]
	Content          Optional[*string]
	Filename         Optional[*string]
	Source           Optional[string]
	SourceType       Optional[string]
	ClientID         Optional[*string]
	Slug             Optional[*string]
	CreatedByAgentID Optional[*string]
	Metadata         Optional[map[string]any]
	EditorData       Optional[any]
	Pages            Optional[any]
	TotalCharCount   Optional[int]
	TotalLineCount   Optional[int]
	IsDeleted        Optional[*bool]
	DeletedAt        Optional[*time.Time]
	Visibility       Optional[string]
	UpdatedAt        Optional[time.Time]
}

// SyncFromFilePatch mirrors the patch accepted by DocumentModel.syncFromFile.
// Name maps to both title and filename; ParentID may be set to nil to detach.
type SyncFromFilePatch struct {
	Name     Optional[string]
	ParentID Optional[*string]
}

// DocumentSourceRecord mirrors the { id, content } projection returned by
// DocumentModel.findBySource.
type DocumentSourceRecord struct {
	ID      string
	Content *string
}

// DocumentRecord is the document model returned by DocumentStore.
//
// SQL NULL values for KnowledgeBaseID, ParentID, FileID, WorkspaceID, Title
// and Filename are represented as empty strings. Content is nil for SQL NULL
// and points to "" for an empty body, preserving the baseline's null/empty
// distinction. EditorData and Pages are nil for SQL NULL. SoftDeleted is true
// only when is_deleted IS TRUE; false and NULL both read as false, matching
// the notTrashed predicate. Metadata is decoded when the stored jsonb value is
// an object; SQL NULL, JSON null and non-object JSON yield a nil map (the
// scope predicates still evaluate the stored jsonb server-side).
//
// FindByID and FindByIDs keep the L3-8 summary projection (Content,
// EditorData, Pages and the other write-side columns stay zero). Create,
// FindOrCreateFolder, FindBySlug and FindByFileID populate the full record.
type DocumentRecord struct {
	ID               string
	KnowledgeBaseID  string
	ParentID         string
	FileID           string
	FileType         string
	UserID           string
	WorkspaceID      string
	Visibility       string
	Title            string
	Description      string
	Content          *string
	Filename         string
	Source           string
	SourceType       string
	ClientID         string
	Slug             string
	CreatedByAgentID string
	TotalCharCount   int
	TotalLineCount   int
	Metadata         map[string]any
	EditorData       any
	Pages            any
	SoftDeleted      bool
	DeletedAt        *time.Time
	AccessedAt       time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}
