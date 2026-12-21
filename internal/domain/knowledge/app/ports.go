package app

import (
	"context"
	"errors"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

// DocumentLookup is the document read port replacing the DocumentModel reads
// writeFlow performs: findBySlug (parent slug resolution), findById (current
// document for moves and fallback fileType/title) and isAncestorOf (parent
// guard cycle detection).
//
// Lookups return (nil, nil) when the row does not exist in the caller's scope.
// The implementation owns visibility/soft-delete scoping, mirroring
// DocumentModel.
type DocumentLookup interface {
	FindByID(ctx context.Context, id string) (*DocumentRecord, error)
	FindBySlug(ctx context.Context, slug string) (*DocumentRecord, error)
	FindByIDs(ctx context.Context, ids []string) ([]*DocumentRecord, error)
	IsAncestorOf(ctx context.Context, ancestorID, nodeID string) (bool, error)
}

// DocumentDeleter hard-deletes a visible document and its visible folder
// descendants, returning the number of document rows removed. It mirrors the
// document cascade inside DocumentService.deleteDocument.
type DocumentDeleter interface {
	DeleteDocument(ctx context.Context, id string) (int64, error)
}

// DocumentWriter is the document creation port replacing
// DocumentService.createDocument. The implementation owns everything the
// baseline service does inside that call: per-document character limit
// enforcement (if not already enforced here), knowledge-base existence and
// visibility inheritance, parent-guard invocation for creates, KB mirror file
// creation, metadata sanitizing and row insertion.
type DocumentWriter interface {
	CreateDocument(ctx context.Context, params CreateDocumentParams) (CreateDocumentResult, error)
}

// RoomWriter is the update port replacing updateDocumentThroughRoom and the
// DocumentService.updateDocument it may call: edit-lock checks, live
// collaboration room routing/projection, history append, mention diffing,
// HTML editorData dropping, per-document character limit and the row update.
//
// It receives the resolved content/editorData and the original update params.
type RoomWriter interface {
	UpdateDocumentThroughRoom(
		ctx context.Context,
		documentID string,
		params UpdateDocumentParams,
		actor Actor,
	) (UpdateDocumentResult, error)
}

// KnowledgeBaseAccess is the restricted-content and browsability port
// replacing apps/server/src/services/knowledgeBaseAccess:
//
//   - AssertContentsNotInRestrictedKnowledgeBase mirrors
//     assertContentsNotInRestrictedKnowledgeBase(ctx, ids): it must reject
//     document ids (docs_*) linked directly or through fileId to a restricted
//     knowledge base with NewForbiddenError("Only knowledge base managers can
//     view this document") and file ids with "...this file".
//   - AssertKnowledgeBaseBrowsable mirrors assertKnowledgeBaseBrowsable(ctx,
//     id) / assertCanPerformResourceAction(action: 'view', knowledgeBase): it
//     must reject a library the caller cannot browse with the baseline typed
//     error (FORBIDDEN or NOT_FOUND as appropriate).
//
// Both methods are only called in workspace scope with non-empty ids; personal
// scope short-circuits in the app layer without touching this port.
type KnowledgeBaseAccess interface {
	AssertKnowledgeBaseBrowsable(ctx context.Context, actor Actor, knowledgeBaseID string) error
	AssertContentsNotInRestrictedKnowledgeBase(ctx context.Context, actor Actor, ids []string) error
}

// ResourceMetaReader replaces getResourceMeta(db, resourceType, resourceId).
// It returns (nil, nil) when the row does not exist or is trashed.
type ResourceMetaReader interface {
	GetResourceMeta(ctx context.Context, resourceType ResourceType, resourceID string) (*ResourceMeta, error)
}

// SetAccessLevelParams mirrors ResourcePermissionModel.setAccessLevel's
// arguments: a workspace-wide subject row on (workspace, resourceType,
// resourceId) with accessLevel, createdBy the caller.
type SetAccessLevelParams struct {
	WorkspaceID  string
	ResourceType ResourceType
	ResourceID   string
	AccessLevel  string
	CreatedBy    string
}

// ResourcePermissionWriter replaces ResourcePermissionModel.setAccessLevel.
// It stores the workspace-wide default access level for a public resource.
type ResourcePermissionWriter interface {
	SetAccessLevel(ctx context.Context, params SetAccessLevelParams) error
}

// ResourcePermissionRemover replaces ResourcePermissionModel.removeAll for
// deleted documents. It removes every workspace-scoped permission row (the
// general access row and collaborator grants) for each resource id.
type ResourcePermissionRemover interface {
	RemoveAllResourcePermissions(
		ctx context.Context,
		workspaceID string,
		resourceType ResourceType,
		resourceIDs []string,
	) error
}

// WorkspaceUsersPermissionsParams mirrors
// RbacModel.getWorkspaceUsersPermissions({ requireMembership, userIds,
// workspaceId }). It returns a map from user id to effective permission codes;
// users without the required membership are omitted.
type WorkspaceUsersPermissionsParams struct {
	RequireMembership bool
	UserIDs           []string
	WorkspaceID       string
}

// WorkspacePermissionsReader replaces RbacModel.getWorkspaceUsersPermissions.
type WorkspacePermissionsReader interface {
	GetWorkspaceUsersPermissions(
		ctx context.Context,
		params WorkspaceUsersPermissionsParams,
	) (map[string][]string, error)
}

// CanViewDocumentContentParams mirrors canViewDocumentContent(params) in
// apps/server/src/services/documentAccess/index.ts: the granted workspace
// permission codes, resource meta, document id, recipient user id and
// workspace id.
type CanViewDocumentContentParams struct {
	GrantedPermissions []string
	Meta               ResourceMeta
	ResourceID         string
	UserID             string
	WorkspaceID        string
}

// DocumentContentAccessChecker replaces canViewDocumentContent. It re-checks
// document general access and restricted-KB membership for one mention
// recipient; returning false suppresses the notification.
type DocumentContentAccessChecker interface {
	CanViewDocumentContent(ctx context.Context, params CanViewDocumentContentParams) (bool, error)
}

// DocumentMentionParams mirrors the notifyDocumentMention call in
// writeFlow.ts:98-105.
type DocumentMentionParams struct {
	ActorUserID     string
	DocumentID      string
	RecipientUserID string
	SavedAt         time.Time
	WorkspaceID     string
}

// DocumentMentionNotifier replaces notifyDocumentMention (the document-mention
// business slot). The app layer already deduplicated recipients, excluded the
// actor and re-checked per-recipient view access; the port performs the
// notification write.
type DocumentMentionNotifier interface {
	NotifyDocumentMention(ctx context.Context, params DocumentMentionParams) error
}

// DocumentEditLockChecker mirrors EditLockService.canWrite('document', id,
// ownerId). It reports whether the caller may write the document body with the
// given session owner id. Implementations should fail open on infrastructure
// errors, matching the baseline advisory Redis lease.
type DocumentEditLockChecker interface {
	CanWriteDocument(
		ctx context.Context,
		actor Actor,
		documentID string,
		lockOwnerID *string,
	) (bool, error)
}

// DocumentWorkRegistrationParams mirrors registerRunDocumentWork's inputs for
// crediting a document write to a running agent operation.
type DocumentWorkRegistrationParams struct {
	Actor          Actor
	DocumentID     string
	OperationID    string
	ChangeType     string
	ToolName       string
	ToolIdentifier string
}

// DocumentWorkRegistrar appends a document Work version for an owned running
// agent operation. The app calls it best-effort and ignores errors, so Work
// bookkeeping can never fail the document write itself.
type DocumentWorkRegistrar interface {
	RegisterDocumentWork(ctx context.Context, params DocumentWorkRegistrationParams) error
}

// ResourceEvent mirrors publishResourceEvent's document fan-out payload.
type ResourceEvent struct {
	ActorID      string
	ResourceType string
	ResourceID   string
	Type         string
	Data         map[string]any
}

// ResourceEventPublisher publishes best-effort realtime resource events.
type ResourceEventPublisher interface {
	PublishResourceEvent(ctx context.Context, event ResourceEvent) error
}

// FileTransferStorageCheckParams mirrors BusinessFileTransferStorageCheckParams
// in packages/business-server/src/lambda-routers/file.ts:17-21.
type FileTransferStorageCheckParams struct {
	AdditionalSize    int64
	TargetUserID      string
	TargetWorkspaceID *string
}

// ErrStorageQuotaExceeded marks a storage quota rejection from a
// FileTransferStorageChecker. The API maps it to Connect ResourceExhausted.
var ErrStorageQuotaExceeded = errors.New("knowledge: storage quota exceeded")

// FileTransferStorageChecker mirrors businessFileTransferStorageCheck: it
// enforces the target user's/workspace's storage quota before a knowledge
// base transfer or copy writes. A nil checker disables enforcement (the
// default, matching the OSS no-op stub); assembly may inject a real quota
// provider. Returning ErrStorageQuotaExceeded rejects with ResourceExhausted;
// returning an *app.Error preserves that baseline refusal kind/message; any
// other error maps to the generic Internal response.
type FileTransferStorageChecker interface {
	CheckFileTransferStorage(
		ctx context.Context,
		params FileTransferStorageCheckParams,
	) error
}

// AfterResponseScheduler mirrors scheduleAfterResponse.ts's after(work) host
// hook. When nil (or when the host cannot defer), the app layer runs the work
// immediately after the update, matching the baseline fallback when no request
// scope/host supports after().
type AfterResponseScheduler interface {
	ScheduleAfterResponse(work func())
}

// DocumentWriteContext is the per-call dependency set and actor identity for
// the knowledge document write flow. It is equivalent to DocumentWriteContext
// in writeFlow.ts:27-34, with every DB/service dependency split into a port.
//
// Callers build one context per request from the verified actor and inject
// implementations. The struct is read-only during a write; keeping one value
// per request without mutating it is safe for concurrent use. Actor identity
// must come from authentication, never from CreateDocumentInput /
// UpdateDocumentInput.
type DocumentWriteContext struct {
	Actor Actor

	// Documents is the document read port (DocumentModel reads).
	Documents DocumentLookup
	// DocumentWriter creates the resolved document row (createDocument).
	DocumentWriter DocumentWriter
	// RoomWriter performs the update through the live room / row writer
	// (updateDocumentThroughRoom).
	RoomWriter RoomWriter
	// DocumentDeleter hard-deletes visible documents and folder descendants.
	DocumentDeleter DocumentDeleter

	// KnowledgeBaseAccess checks browsability and restricted-KB content.
	KnowledgeBaseAccess KnowledgeBaseAccess
	// ResourceMeta reads creator/visibility/workspace of a resource
	// (getResourceMeta).
	ResourceMeta ResourceMetaReader
	// ResourcePermissions writes the default access level for public documents
	// (ResourcePermissionModel.setAccessLevel).
	ResourcePermissions ResourcePermissionWriter
	// ResourcePermissionRemove clears permission rows for deleted documents
	// (ResourcePermissionModel.removeAll).
	ResourcePermissionRemove ResourcePermissionRemover
	// WorkspacePermissions reads effective permission codes for mention
	// recipients (RbacModel.getWorkspaceUsersPermissions).
	WorkspacePermissions WorkspacePermissionsReader
	// DocumentContentAccess re-checks whether a mention recipient can view
	// the document (canViewDocumentContent).
	DocumentContentAccess DocumentContentAccessChecker
	// MentionNotifier sends one mention notification (notifyDocumentMention).
	MentionNotifier DocumentMentionNotifier
	// WorkRegistrar credits document writes to a running agent operation.
	WorkRegistrar DocumentWorkRegistrar
	// ResourceEvents publishes realtime document change events.
	ResourceEvents ResourceEventPublisher
	// AfterResponse optionally defers the mention fan-out until the response
	// has been delivered. nil runs it immediately after the update.
	AfterResponse AfterResponseScheduler

	// SnapshotBuilder builds Lexical editorData from Markdown
	// (createMarkdownEditorSnapshot). Only needed when a write carries
	// Markdown without valid editorData.
	SnapshotBuilder core.MarkdownSnapshotBuilder
	// CharLimitChecker decides the per-document character limit. nil uses the
	// baseline default UnlimitedDocumentCharLimitChecker.
	CharLimitChecker core.DocumentCharLimitChecker
}
