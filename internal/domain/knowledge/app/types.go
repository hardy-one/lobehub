package app

import (
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

// Actor is the authenticated caller and workspace scope of one write. It is
// built by the caller from the verified request actor and injected through
// DocumentWriteContext; write inputs never carry or override identity.
//
// WorkspaceID is "" for personal scope, matching the baseline usages of
// workspaceId (undefined/null) in writeFlow.ts.
type Actor struct {
	UserID      string
	WorkspaceID string
}

// HasWorkspace reports whether the actor is scoped to a team workspace.
func (a Actor) HasWorkspace() bool { return a.WorkspaceID != "" }

// ResourceType mirrors PermissionResourceType for the resource rows writeFlow
// reads and writes (getResourceMeta / setAccessLevel).
type ResourceType string

const (
	// ResourceTypeDocument is the `document` permission resource type.
	ResourceTypeDocument ResourceType = "document"
	// ResourceTypeKnowledgeBase is the `knowledgeBase` permission resource type.
	ResourceTypeKnowledgeBase ResourceType = "knowledgeBase"
)

// DefaultDocumentAccessLevel mirrors
// DEFAULT_RESOURCE_ACCESS_LEVELS.document (`edit`) in
// packages/database/src/schemas/resourcePermission.ts.
const DefaultDocumentAccessLevel = "edit"

// ResourceMeta mirrors ResourceMeta in
// apps/server/src/services/resourcePermission/index.ts. Visibility and
// WorkspaceID are "" when the underlying column is SQL NULL (the baseline
// TypeScript values are `string | null`).
type ResourceMeta struct {
	UserID      string
	Visibility  string
	WorkspaceID string
}

// OptionalString mirrors a `string | null | undefined` input field.
//
//   - Set == false: the field was absent (TypeScript undefined).
//   - Set == true and Value == nil: an explicit null.
//   - Set == true and Value != nil: the string value (including "").
//
// For UpdateDocumentInput.ParentID this distinction is semantic: an absent
// field leaves the parent untouched, an explicit null detaches the document
// from its parent, and a string moves it.
type OptionalString struct {
	Set   bool
	Value *string
}

// AbsentString returns an absent OptionalString (zero value).
func AbsentString() OptionalString { return OptionalString{} }

// NullString returns an explicit-null OptionalString.
func NullString() OptionalString { return OptionalString{Set: true} }

// StringValue returns a present string OptionalString.
func StringValue(value string) OptionalString {
	return OptionalString{Set: true, Value: &value}
}

// String returns the string value, or "" for absent/null.
func (o OptionalString) String() string {
	if !o.Set || o.Value == nil {
		return ""
	}
	return *o.Value
}

// IsNull reports whether the field is explicitly null.
func (o OptionalString) IsNull() bool { return o.Set && o.Value == nil }

// DocumentRecord is the minimal document projection writeFlow reads from the
// baseline DocumentModel (findBySlug / findById). SQL NULL values for ParentID,
// FileID and KnowledgeBaseID are represented as "".
//
// Content and EditorData are optional projections used by tests and future
// write-limit implementations; the current write flow never reads them.
type DocumentRecord struct {
	ID              string
	ParentID        string
	FileID          string
	KnowledgeBaseID string
	FileType        string
	Title           string
	Visibility      string
	Content         *string
	EditorData      any
}

// CreateDocumentInput mirrors CreateDocumentInput in
// apps/server/src/services/document/writeFlow.ts:150-170. Optional string
// fields are pointers so absence is preserved; strings that the baseline uses
// as ids (knowledgeBaseId, parentId) are plain strings where "" means absent.
type CreateDocumentInput struct {
	Content         *string
	EditorData      *string
	FileType        *string
	KnowledgeBaseID string
	Metadata        map[string]any
	ParentID        string
	Slug            *string
	Title           string
	Visibility      *string // "private" | "public"; nil means absent
	OperationID     string
}

// CreateDocumentParams is what the DocumentWriter port receives after the
// write flow resolves the parent slug and Markdown/editorData (baseline
// createDocumentFromInput passes `{ ...input, content, editorData, parentId }`
// to DocumentService.createDocument).
type CreateDocumentParams struct {
	Content         *string
	EditorData      any
	FileType        *string
	KnowledgeBaseID string
	Metadata        map[string]any
	ParentID        string
	Slug            *string
	Title           string
	Visibility      *string
}

// CreateDocumentResult is the created document projection returned to the
// caller. It carries the fields writeFlow and its callers use (not the full
// DocumentItem row).
type CreateDocumentResult struct {
	ID              string         `json:"id"`
	ParentID        string         `json:"parentId,omitempty"`
	FileID          string         `json:"fileId,omitempty"`
	KnowledgeBaseID string         `json:"knowledgeBaseId,omitempty"`
	FileType        string         `json:"fileType,omitempty"`
	Title           string         `json:"title"`
	Visibility      string         `json:"visibility,omitempty"`
	Content         *string        `json:"content,omitempty"`
	EditorData      any            `json:"editorData,omitempty"`
	Metadata        map[string]any `json:"metadata,omitempty"`
	CreatedAt       time.Time      `json:"createdAt,omitempty"`
	UpdatedAt       time.Time      `json:"updatedAt,omitempty"`
}

// DocumentHistoryAttribution mirrors DocumentHistoryAttribution in
// apps/server/src/services/document/types.ts.
type DocumentHistoryAttribution struct {
	AgentID     string
	EditorIDs   []string
	OperationID string
}

// UpdateDocumentInput mirrors UpdateDocumentInput in writeFlow.ts:180-184,
// which extends UpdateDocumentParams (types.ts:65-99) and replaces editorData
// with a serialized JSON string. Optional fields are pointers, ParentID is
// tri-state OptionalString, and Metadata nil means absent.
type UpdateDocumentInput struct {
	ID                   string
	BreakAutosaveWindow  *bool
	Content              *string
	EditorData           *string // serialized editor JSON; ""/nil means absent
	ExpectedUpdatedAt    *time.Time
	FileType             *string
	History              *DocumentHistoryAttribution
	LockOwnerID          *string
	Metadata             map[string]any
	OperationID          string
	Origin               string // "" absent; "room-projection" mirrors the literal union
	ParentID             OptionalString
	RestoreFromHistoryID *string
	SaveSource           string
	Title                *string
	WriteSource          core.DocumentWriteSource
}

// UpdateDocumentParams is the resolved parameter object handed to the
// RoomWriter port (baseline updateDocumentFromInput builds `{ ...params,
// content, editorData }` and passes it to updateDocumentThroughRoom).
//
// Content and EditorData are the values returned by core.ResolveDocumentWrite;
// all other fields are forwarded from UpdateDocumentInput unchanged.
type UpdateDocumentParams struct {
	BreakAutosaveWindow  *bool
	Content              *string
	EditorData           any
	ExpectedUpdatedAt    *time.Time
	FileType             *string
	History              *DocumentHistoryAttribution
	LockOwnerID          *string
	Metadata             map[string]any
	Origin               string
	ParentID             OptionalString
	RestoreFromHistoryID *string
	SaveSource           string
	Title                *string
	WriteSource          core.DocumentWriteSource
}

// UpdateDocumentResult mirrors UpdateDocumentResult in
// apps/server/src/services/document/types.ts:100-113.
type UpdateDocumentResult struct {
	AddedMentionUserIDs []string   `json:"addedMentionUserIds,omitempty"`
	HistoryAppended     bool       `json:"historyAppended"`
	ID                  string     `json:"id"`
	SavedAt             *time.Time `json:"savedAt,omitempty"`
	UpdatedAt           time.Time  `json:"updatedAt"`
	// HistoryID is the appended/coalesced document_histories id when
	// HistoryAppended is true. It is an internal field (not part of the RPC).
	HistoryID string `json:"-"`
	// Changed reports whether the update row was written (updates or history).
	Changed bool `json:"-"`
}
