package api

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	knowledgev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge/knowledgev1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// knowledgeBaseStore is the per-request store surface consumed by the handler.
// *store.KnowledgeBaseStore satisfies it.
type knowledgeBaseStore interface {
	FindByID(ctx context.Context, id string, callerAgentVisibility ...store.CallerAgentVisibility) (*store.KnowledgeBaseRecord, error)
	Query(ctx context.Context, options store.KnowledgeBaseQueryOptions) ([]store.KnowledgeBaseRecord, error)
	Create(ctx context.Context, input store.CreateKnowledgeBaseInput) (*store.KnowledgeBaseRecord, error)
	Update(ctx context.Context, id string, patch store.KnowledgeBaseUpdate) (int64, error)
	Delete(ctx context.Context, id string) (int64, error)
	AddFilesToKnowledgeBase(ctx context.Context, knowledgeBaseID string, fileIDs []string) ([]store.KnowledgeBaseFileRecord, error)
	RemoveFilesFromKnowledgeBase(ctx context.Context, knowledgeBaseID string, ids []string) (int64, error)
	SetVisibility(ctx context.Context, id string, visibility string) (bool, error)
	TransferTo(ctx context.Context, id string, targetWorkspaceID *string, targetUserID string, targetVisibility *string) (string, error)
	CopyToWorkspace(ctx context.Context, id string, targetWorkspaceID *string, targetUserID string, targetVisibility *string) (string, error)
	ReorderItems(ctx context.Context, params store.ReorderKnowledgeItemsParams) (bool, error)
	InspectDocumentTree(ctx context.Context, knowledgeBaseID string) (store.KnowledgeTreeHealth, error)
	ReRootUnreachableDocuments(ctx context.Context, knowledgeBaseID string) (int64, error)
	AgentSpaces(ctx context.Context) ([]store.AgentSpaceRecord, error)
	HasForeignLinkedRows(ctx context.Context, id string) (bool, error)
	CountFileUsage(ctx context.Context, id string) (int64, error)
}

type knowledgeBaseStoreFactory func(*sql.DB, store.KnowledgeBaseStoreOptions) knowledgeBaseStore

// fileStore is the per-request file read surface consumed by the handler's
// mixed knowledge-item accessibility check. *store.FileStore satisfies it.
type fileStore interface {
	FindByIDs(ctx context.Context, ids []string, fileScopes ...core.FileAccessScope) ([]*store.FileRecord, error)
}

type fileStoreFactory func(*sql.DB, store.FileStoreOptions) fileStore

// documentStore is the per-request document read surface consumed by the
type documentStore interface {
	FindByIDFull(ctx context.Context, id string) (*store.DocumentRecord, error)
	FindByIDs(ctx context.Context, ids []string) ([]*store.DocumentRecord, error)
	QueryDocuments(ctx context.Context, params store.QueryDocumentsParams) (store.QueryDocumentsResult, error)
	FolderBreadcrumb(ctx context.Context, slugOrID string) ([]store.FolderBreadcrumbItem, error)
	SetVisibility(ctx context.Context, id string, visibility string) ([]string, error)
	TransferTo(ctx context.Context, documentID string, targetWorkspaceID *string, targetUserID string, targetVisibility *string, forbidForeignRows bool) ([]string, error)
}

// documentHistoryStore is the per-request document history surface consumed
// by the handler. *store.DocumentHistoryStore satisfies it.
type documentHistoryStore interface {
	CreateHistory(ctx context.Context, input store.CreateDocumentHistoryInput) (*store.DocumentHistorySaveResult, error)
	GetHistory(ctx context.Context, documentID string, historyID string, options ...store.DocumentHistoryAccessOptions) (*store.DocumentHistoryItem, error)
	GetHistoryItems(ctx context.Context, documentID string, fromHistoryID string, toHistoryID string, options ...store.DocumentHistoryAccessOptions) (store.CompareDocumentHistoryItemsResult, error)
	ListHistory(ctx context.Context, input store.ListDocumentHistoryInput, options ...store.DocumentHistoryAccessOptions) (store.ListDocumentHistoryResult, error)
}
type documentStoreFactory func(*sql.DB, store.DocumentStoreOptions) documentStore

type documentHistoryStoreFactory func(*sql.DB, store.DocumentHistoryStoreOptions) documentHistoryStore

// KnowledgeBaseHandler adapts the knowledge KnowledgeService RPCs to the
// PostgreSQL knowledge base, document and document history stores. Actor and
// workspace come exclusively from the kernel.ActorContext injected into the
// request context by the edge authn layer; request messages never carry
// identity. A new scoped store is constructed for every request.
type KnowledgeBaseHandler struct {
	db                  *sql.DB
	newStore            knowledgeBaseStoreFactory
	newDocumentStore    documentStoreFactory
	newFileStore        fileStoreFactory
	newHistoryStore     documentHistoryStoreFactory
	newWriteContext     func(app.Actor) *app.DocumentWriteContext
	writeOptions        []wiring.DocumentWriteContextOption
	canEditDocumentPage func(context.Context, app.Actor, string) (bool, error)
	knowledgeBaseAccess *wiring.KnowledgeBaseAccess
	documentViewAccess  *wiring.DocumentViewAccessResolver
	urlAccessor         core.FileURLAccessor
	objectStorage       wiring.ObjectStorage
	now                 func() time.Time
	documentParse       *wiring.DocumentParseService
	documentAccess      *wiring.DocumentResourceAccess
	editLockStore       app.DocumentEditLockStore
	storageQuota        app.FileTransferStorageChecker
	agentSpacesDisabled bool
	resourceEvents      app.ResourceEventPublisher
}

// KnowledgeBaseHandlerOption customizes a KnowledgeBaseHandler.
type KnowledgeBaseHandlerOption func(*KnowledgeBaseHandler)

// WithKnowledgeBaseStorageQuota injects the storage-quota checker invoked
// before KnowledgeBaseStore.TransferTo / CopyToWorkspace writes (mirrors
// businessFileTransferStorageCheck). A nil checker disables quota enforcement,
// which is the default; assembly can enable it by supplying an implementation.
func WithKnowledgeBaseStorageQuota(
	checker app.FileTransferStorageChecker,
) KnowledgeBaseHandlerOption {
	return func(h *KnowledgeBaseHandler) { h.storageQuota = checker }
}

// WithKnowledgeBaseAgentSpacesEnabled toggles the enableAgentKnowledgeSpace
// runtime-config feature flag for GetAgentSpaces (default true). When false,
// GetAgentSpaces returns an empty list before checking membership or reading
// stores, matching the baseline early return when the flag is off.
func WithKnowledgeBaseAgentSpacesEnabled(enabled bool) KnowledgeBaseHandlerOption {
	return func(h *KnowledgeBaseHandler) { h.agentSpacesDisabled = !enabled }
}

// WithKnowledgeBaseResourceEventPublisher injects the best-effort resource
// event publisher for knowledge-base visibility changes (SetVisibility,
// Publish, and Transfer/Copy visibility overrides). The default is
// wiring.NoopResourceEventPublisher, matching the baseline knowledgeBase
// router which emits no resource event.
func WithKnowledgeBaseResourceEventPublisher(
	publisher app.ResourceEventPublisher,
) KnowledgeBaseHandlerOption {
	return func(h *KnowledgeBaseHandler) {
		if publisher != nil {
			h.resourceEvents = publisher
		}
	}
}

// WithKnowledgeBaseURLAccessor injects the file URL accessor used to resolve
// Document.source for file-backed documents.
func WithKnowledgeBaseURLAccessor(
	accessor core.FileURLAccessor,
) KnowledgeBaseHandlerOption {
	return func(h *KnowledgeBaseHandler) { h.urlAccessor = accessor }
}

// WithKnowledgeBaseObjectStorage injects the object storage adapter used to
// remove the stored objects of files cascade-deleted by DeleteDocument(s) and
// DeleteKnowledgeBase(s).
func WithKnowledgeBaseObjectStorage(
	objectStorage wiring.ObjectStorage,
) KnowledgeBaseHandlerOption {
	return func(h *KnowledgeBaseHandler) { h.objectStorage = objectStorage }
}

// WithKnowledgeBaseClock injects the handler clock.
func WithKnowledgeBaseClock(clock func() time.Time) KnowledgeBaseHandlerOption {
	return func(h *KnowledgeBaseHandler) {
		if clock != nil {
			h.now = clock
		}
	}
}

// WithKnowledgeBaseWriteOptions appends DocumentWriteContext options used by
// the document write RPCs (for example a MentionNotifier, edit-lock checker,
// Work registrar or resource-event publisher). Options run after the handler's
// defaults, so callers can replace them.
func WithKnowledgeBaseWriteOptions(
	options ...wiring.DocumentWriteContextOption,
) KnowledgeBaseHandlerOption {
	return func(h *KnowledgeBaseHandler) {
		for _, option := range options {
			if option != nil {
				h.writeOptions = append(h.writeOptions, option)
			}
		}
	}
}

// WithKnowledgeBaseDocumentParseService replaces the file-parse service used
// by ParseDocument and ParseFileContent (tests inject fake readers/parsers).
func WithKnowledgeBaseDocumentParseService(
	service *wiring.DocumentParseService,
) KnowledgeBaseHandlerOption {
	return func(h *KnowledgeBaseHandler) { h.documentParse = service }
}

// WithKnowledgeBaseDocumentResourceAccess replaces the document action
// evaluator used by visibility and transfer guards.
func WithKnowledgeBaseDocumentResourceAccess(
	access *wiring.DocumentResourceAccess,
) KnowledgeBaseHandlerOption {
	return func(h *KnowledgeBaseHandler) { h.documentAccess = access }
}

// WithKnowledgeBaseEditLockStore replaces the collaborative edit lock store
// used by the lock RPCs (tests inject an in-memory store).
func WithKnowledgeBaseEditLockStore(
	store app.DocumentEditLockStore,
) KnowledgeBaseHandlerOption {
	return func(h *KnowledgeBaseHandler) { h.editLockStore = store }
}

var (
	_ knowledgev1connect.KnowledgeServiceHandler        = (*KnowledgeBaseHandler)(nil)
	_ knowledgev1connect.KnowledgeBaseOpsServiceHandler = (*KnowledgeBaseHandler)(nil)
)

// NewKnowledgeBaseHandler builds a handler over the PostgreSQL pool.
func NewKnowledgeBaseHandler(
	db *sql.DB,
	options ...KnowledgeBaseHandlerOption,
) *KnowledgeBaseHandler {
	pageAccess := wiring.NewPageAccessResolver(db)
	h := &KnowledgeBaseHandler{
		db: db,
		newStore: func(db *sql.DB, opts store.KnowledgeBaseStoreOptions) knowledgeBaseStore {
			return store.NewKnowledgeBaseStore(db, opts)
		},
		newDocumentStore: func(db *sql.DB, opts store.DocumentStoreOptions) documentStore {
			return store.NewDocumentStore(db, opts)
		},
		newFileStore: func(db *sql.DB, opts store.FileStoreOptions) fileStore {
			return store.NewFileStore(db, opts)
		},
		newHistoryStore: func(db *sql.DB, opts store.DocumentHistoryStoreOptions) documentHistoryStore {
			return store.NewDocumentHistoryStore(db, opts)
		},
		newWriteContext:     nil,
		canEditDocumentPage: pageAccess.CanEditPage,
		knowledgeBaseAccess: wiring.NewKnowledgeBaseAccess(db),
		documentViewAccess:  wiring.NewDocumentViewAccessResolver(db),
		documentParse:       wiring.NewDefaultDocumentParseService(db),
		documentAccess:      wiring.NewDocumentResourceAccess(db),
		editLockStore:       wiring.NewEditLockStoreFromEnv(),
		resourceEvents:      wiring.NoopResourceEventPublisher{},
		now:                 time.Now,
	}
	h.newWriteContext = func(actor app.Actor) *app.DocumentWriteContext {
		writeOptions := make([]wiring.DocumentWriteContextOption, 0, len(h.writeOptions)+1)
		writeOptions = append(writeOptions, wiring.WithDocumentObjectStorage(h.objectStorage))
		writeOptions = append(writeOptions, h.writeOptions...)
		return wiring.NewDocumentWriteContext(
			db, actor, writeOptions...,
		)
	}
	if accessor, err := wiring.NewS3FileURLAccessorFromEnv(db); err == nil {
		h.urlAccessor = accessor
	}
	if objectStorage, err := wiring.NewS3ObjectStorageFromEnv(); err == nil {
		h.objectStorage = objectStorage
	}
	for _, option := range options {
		if option != nil {
			option(h)
		}
	}
	return h
}

// Handler returns the ConnectRPC mount path and HTTP handler for this service.
func (h *KnowledgeBaseHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return knowledgev1connect.NewKnowledgeServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *KnowledgeBaseHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// OpsHandler returns the ConnectRPC mount path and HTTP handler for the
// KnowledgeBaseOpsService (visibility, publish, transfer, copy, reorder,
// tree repair/health, agent spaces).
func (h *KnowledgeBaseHandler) OpsHandler(opts ...connect.HandlerOption) (string, http.Handler) {
	return knowledgev1connect.NewKnowledgeBaseOpsServiceHandler(h, opts...)
}

// MountOps registers KnowledgeBaseOpsService on mux at its generated path.
func (h *KnowledgeBaseHandler) MountOps(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.OpsHandler(opts...)
	mux.Handle(path, handler)
}

// CreateKnowledgeBase creates a knowledge base in the caller's scope and
// returns its generated id.
func (h *KnowledgeBaseHandler) CreateKnowledgeBase(ctx context.Context, req *connect.Request[knowledgev1.CreateKnowledgeBaseRequest]) (*connect.Response[knowledgev1.CreateKnowledgeBaseResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.assertScopedPermission(ctx, actor, knowledgeBaseCreatePermission); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if msg.GetName() == "" {
		return nil, invalidArgument("name is required")
	}

	input := store.CreateKnowledgeBaseInput{Name: msg.GetName()}
	if msg.Avatar != nil {
		avatar := msg.GetAvatar()
		input.Avatar = &avatar
	}
	if msg.Description != nil {
		description := msg.GetDescription()
		input.Description = &description
	}
	if cover := msg.GetCover(); cover != "" {
		input.Settings = map[string]any{"cover": cover}
	}
	if msg.Visibility != nil {
		visibility, mapErr := mapVisibilityToStore(msg.GetVisibility())
		if mapErr != nil {
			return nil, mapErr
		}
		input.Visibility = &visibility
	}

	rec, err := h.requestStore(actor).Create(ctx, input)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if rec == nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.CreateKnowledgeBaseResponse{Id: rec.ID}), nil
}

// GetKnowledgeBase returns one knowledge base visible in the caller's scope.
func (h *KnowledgeBaseHandler) GetKnowledgeBase(ctx context.Context, req *connect.Request[knowledgev1.GetKnowledgeBaseRequest]) (*connect.Response[knowledgev1.GetKnowledgeBaseResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := req.Msg.GetId()
	if id == "" {
		return nil, invalidArgument("id is required")
	}

	rec, err := h.requestStore(actor).FindByID(ctx, id)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError()
	}
	if err := h.assertKnowledgeBaseBrowsable(ctx, actor, id); err != nil {
		return nil, err
	}
	message, err := mapKnowledgeBaseRecord(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.GetKnowledgeBaseResponse{KnowledgeBase: message}), nil
}

// ListKnowledgeBases returns the user knowledge bases visible in the caller's
// scope ordered by updated_at DESC.
func (h *KnowledgeBaseHandler) ListKnowledgeBases(ctx context.Context, req *connect.Request[knowledgev1.ListKnowledgeBasesRequest]) (*connect.Response[knowledgev1.ListKnowledgeBasesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}

	options := store.KnowledgeBaseQueryOptions{}
	if req.Msg.Visibility != nil {
		visibility, mapErr := mapVisibilityToStore(req.Msg.GetVisibility())
		if mapErr != nil {
			return nil, mapErr
		}
		options.Visibility = visibility
	}
	if err := h.requireWorkspaceMember(ctx, actor); err != nil {
		return nil, err
	}

	records, err := h.requestStore(actor).Query(ctx, options)
	if err != nil {
		return nil, mapStoreError(err)
	}
	messages, err := h.mapKnowledgeBaseList(ctx, actor, records)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&knowledgev1.ListKnowledgeBasesResponse{KnowledgeBases: messages}), nil
}

// mapKnowledgeBaseList mirrors getKnowledgeBases: restricted libraries are
// filtered out, then workspace lists annotate memberRestricted (workspace-wide
// `use` row) and permissionManageable (creator or knowledge_base:update:all).
func (h *KnowledgeBaseHandler) mapKnowledgeBaseList(
	ctx context.Context,
	actor *kernel.ActorContext,
	records []store.KnowledgeBaseRecord,
) ([]*knowledgev1.KnowledgeBase, error) {
	if actor == nil || actor.WorkspaceID() == "" {
		return mapKnowledgeBaseRecords(records)
	}
	restrictedIDs, err := h.restrictedKnowledgeBaseIDs(ctx, actor)
	if err != nil {
		return nil, err
	}
	restrictedSet := make(map[string]struct{}, len(restrictedIDs))
	for _, id := range restrictedIDs {
		restrictedSet[id] = struct{}{}
	}
	useLevelSet, err := h.useLevelKnowledgeBaseIDSet(ctx, actor)
	if err != nil {
		return nil, err
	}
	hasAllScope, _, err := h.workspaceScopedPermissionMatches(
		ctx, actor, knowledgeBaseUpdatePermission,
	)
	if err != nil {
		return nil, err
	}

	messages := make([]*knowledgev1.KnowledgeBase, 0, len(records))
	for i := range records {
		rec := records[i]
		if _, restricted := restrictedSet[rec.ID]; restricted {
			continue
		}
		message, mapErr := mapKnowledgeBaseRecord(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		memberRestricted := false
		if _, ok := useLevelSet[rec.ID]; ok {
			memberRestricted = true
		}
		permissionManageable := hasAllScope || rec.UserID == actor.UserID()
		message.MemberRestricted = &memberRestricted
		message.PermissionManageable = &permissionManageable
		messages = append(messages, message)
	}
	return messages, nil
}

// UpdateKnowledgeBase patches the presentation fields of a visible knowledge
// base. Cover merges into the existing settings object.
func (h *KnowledgeBaseHandler) UpdateKnowledgeBase(ctx context.Context, req *connect.Request[knowledgev1.UpdateKnowledgeBaseRequest]) (*connect.Response[knowledgev1.UpdateKnowledgeBaseResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.assertScopedPermission(ctx, actor, knowledgeBaseUpdatePermission); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	id := msg.GetId()
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	if msg.Value == nil {
		return nil, invalidArgument("value is required")
	}

	st := h.requestStore(actor)
	existing, err := st.FindByID(ctx, id)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if existing == nil {
		return nil, notFoundError()
	}
	if err := h.assertKnowledgeBaseBrowsable(ctx, actor, id); err != nil {
		return nil, err
	}

	value := msg.Value
	var patch store.KnowledgeBaseUpdate
	if value.Name != nil {
		patch.Name = store.SetOptional(value.GetName())
	}
	if value.Avatar != nil {
		avatar := value.GetAvatar()
		patch.Avatar = store.SetOptional(&avatar)
	}
	if value.Description != nil {
		description := value.GetDescription()
		patch.Description = store.SetOptional(&description)
	}
	if value.Cover != nil {
		patch.Settings = store.SetOptional(mergeKnowledgeBaseCover(existing.Settings, value.GetCover()))
	}

	updated, err := st.Update(ctx, id, patch)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if updated == 0 {
		return nil, notFoundError()
	}
	return connect.NewResponse(&knowledgev1.UpdateKnowledgeBaseResponse{Updated: updated}), nil
}

// DeleteKnowledgeBase hard-deletes one visible knowledge base.
func (h *KnowledgeBaseHandler) DeleteKnowledgeBase(ctx context.Context, req *connect.Request[knowledgev1.DeleteKnowledgeBaseRequest]) (*connect.Response[knowledgev1.DeleteKnowledgeBaseResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.assertScopedPermission(ctx, actor, knowledgeBaseDeletePermission); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := req.Msg.GetId()
	if id == "" {
		return nil, invalidArgument("id is required")
	}

	st := h.requestStore(actor)
	existing, err := st.FindByID(ctx, id)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if existing == nil {
		return nil, notFoundError()
	}
	if existing.Type == "agent" || existing.Type == "project" {
		return nil, permissionDenied("knowledge base belongs to an agent or project")
	}
	if err := h.assertKnowledgeBaseBrowsable(ctx, actor, id); err != nil {
		return nil, err
	}

	deleted, err := st.Delete(ctx, id)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if deleted == 0 {
		return nil, notFoundError()
	}
	return connect.NewResponse(&knowledgev1.DeleteKnowledgeBaseResponse{Deleted: deleted}), nil
}

// DeleteAllKnowledgeBases hard-deletes every user knowledge base visible in
// the caller's scope. It mirrors the baseline removeAllKnowledgeBases flow:
// list through store.Query (which excludes dedicated agent/project libraries
// via isUserKnowledgeBase), then delete each library sequentially through
// store.Delete.
func (h *KnowledgeBaseHandler) DeleteAllKnowledgeBases(ctx context.Context, req *connect.Request[knowledgev1.DeleteAllKnowledgeBasesRequest]) (*connect.Response[knowledgev1.DeleteAllKnowledgeBasesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.assertScopedPermission(ctx, actor, knowledgeBaseDeletePermission); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}

	st := h.requestStore(actor)
	records, err := st.Query(ctx, store.KnowledgeBaseQueryOptions{})
	if err != nil {
		return nil, mapStoreError(err)
	}
	if actor.WorkspaceID() != "" {
		restrictedIDs, restrictedErr := h.restrictedKnowledgeBaseIDs(ctx, actor)
		if restrictedErr != nil {
			return nil, restrictedErr
		}
		restrictedSet := make(map[string]struct{}, len(restrictedIDs))
		for _, id := range restrictedIDs {
			restrictedSet[id] = struct{}{}
		}
		filtered := make([]store.KnowledgeBaseRecord, 0, len(records))
		for _, rec := range records {
			if _, restricted := restrictedSet[rec.ID]; restricted {
				continue
			}
			filtered = append(filtered, rec)
		}
		records = filtered
	}
	var deleted int64
	for _, rec := range records {
		affected, deleteErr := st.Delete(ctx, rec.ID)
		if deleteErr != nil {
			return nil, mapStoreError(deleteErr)
		}
		deleted += affected
	}
	return connect.NewResponse(&knowledgev1.DeleteAllKnowledgeBasesResponse{Deleted: deleted}), nil
}

// AddFilesToKnowledgeBase links files and documents to a visible knowledge
// base.
func (h *KnowledgeBaseHandler) AddFilesToKnowledgeBase(ctx context.Context, req *connect.Request[knowledgev1.AddFilesToKnowledgeBaseRequest]) (*connect.Response[knowledgev1.AddFilesToKnowledgeBaseResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.assertScopedPermission(ctx, actor, knowledgeBaseUpdatePermission); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	knowledgeBaseID := msg.GetKnowledgeBaseId()
	if knowledgeBaseID == "" {
		return nil, invalidArgument("knowledgeBaseId is required")
	}

	st := h.requestStore(actor)
	existing, err := st.FindByID(ctx, knowledgeBaseID)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if existing == nil {
		return nil, notFoundError()
	}
	if err := h.assertKnowledgeBaseBrowsable(ctx, actor, knowledgeBaseID); err != nil {
		return nil, err
	}
	if err := h.assertKnowledgeItemsAccessible(ctx, actor, msg.GetIds()); err != nil {
		return nil, err
	}

	records, err := st.AddFilesToKnowledgeBase(ctx, knowledgeBaseID, msg.GetIds())
	if err != nil {
		return nil, mapStoreError(err)
	}
	return connect.NewResponse(&knowledgev1.AddFilesToKnowledgeBaseResponse{
		Files: mapKnowledgeBaseFileRecords(records),
	}), nil
}

// RemoveFilesFromKnowledgeBase unlinks files and documents from a visible
// knowledge base.
func (h *KnowledgeBaseHandler) RemoveFilesFromKnowledgeBase(ctx context.Context, req *connect.Request[knowledgev1.RemoveFilesFromKnowledgeBaseRequest]) (*connect.Response[knowledgev1.RemoveFilesFromKnowledgeBaseResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.assertScopedPermission(ctx, actor, knowledgeBaseUpdatePermission); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	knowledgeBaseID := msg.GetKnowledgeBaseId()
	if knowledgeBaseID == "" {
		return nil, invalidArgument("knowledgeBaseId is required")
	}

	st := h.requestStore(actor)
	existing, err := st.FindByID(ctx, knowledgeBaseID)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if existing == nil {
		return nil, notFoundError()
	}
	if err := h.assertKnowledgeBaseBrowsable(ctx, actor, knowledgeBaseID); err != nil {
		return nil, err
	}
	if err := h.assertKnowledgeItemsAccessible(ctx, actor, msg.GetIds()); err != nil {
		return nil, err
	}

	removed, err := st.RemoveFilesFromKnowledgeBase(ctx, knowledgeBaseID, msg.GetIds())
	if err != nil {
		return nil, mapStoreError(err)
	}
	return connect.NewResponse(&knowledgev1.RemoveFilesFromKnowledgeBaseResponse{Removed: removed}), nil
}

// resolveActor obtains the verified actor from the authn-injected context.
func (h *KnowledgeBaseHandler) resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
	if h == nil || h.newStore == nil {
		return nil, internalError()
	}
	actor, ok := kernel.ActorContextFrom(ctx)
	if !ok || actor == nil || actor.UserID() == "" ||
		actor.PrincipalType() == kernel.PrincipalAnonymous || !actor.PrincipalType().IsValid() {
		return nil, unauthenticatedError()
	}
	return actor, nil
}

// requestStore builds a per-request knowledge base store scoped to the
// verified actor. A blank workspace id selects personal mode (nil pointer).
func (h *KnowledgeBaseHandler) requestStore(actor *kernel.ActorContext) knowledgeBaseStore {
	var workspaceID *string
	if ws := actor.WorkspaceID(); ws != "" {
		workspaceID = &ws
	}
	return h.newStore(h.db, store.KnowledgeBaseStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceID,
		DeleteOptions: store.KnowledgeBaseDeleteOptions{
			ObjectDeleter: wiring.NewFileObjectDeleter(h.objectStorage),
		},
	})
}
