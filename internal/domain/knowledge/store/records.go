package store

import "time"

// MaxParentWalkDepth mirrors MAX_DOCUMENT_PARENT_WALK_DEPTH in
// packages/database/src/models/document.ts. A node counts as depth 1, so the
// walk reaches at most 511 parent hops.
const MaxParentWalkDepth = 512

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
}

// DocumentRecord is the document read model returned by DocumentStore.
//
// SQL NULL values for KnowledgeBaseID, ParentID, FileID, WorkspaceID, Title
// and Filename are represented as empty strings. SoftDeleted is true only when
// is_deleted IS TRUE; false and NULL both read as false, matching the
// notTrashed predicate. Metadata is decoded when the stored jsonb value is an
// object; SQL NULL, JSON null and non-object JSON yield a nil map (the scope
// predicates still evaluate the stored jsonb server-side).
type DocumentRecord struct {
	ID              string
	KnowledgeBaseID string
	ParentID        string
	FileID          string
	FileType        string
	UserID          string
	WorkspaceID     string
	Visibility      string
	Title           string
	Filename        string
	Metadata        map[string]any
	SoftDeleted     bool
	DeletedAt       *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}
