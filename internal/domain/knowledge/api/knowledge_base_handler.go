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
}

type knowledgeBaseStoreFactory func(*sql.DB, store.KnowledgeBaseStoreOptions) knowledgeBaseStore

// documentStore is the per-request document read surface consumed by the
type documentStore interface {
	FindByIDFull(ctx context.Context, id string) (*store.DocumentRecord, error)
	QueryDocuments(ctx context.Context, params store.QueryDocumentsParams) (store.QueryDocumentsResult, error)
	FolderBreadcrumb(ctx context.Context, slugOrID string) ([]store.FolderBreadcrumbItem, error)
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
	newHistoryStore     documentHistoryStoreFactory
	newWriteContext     func(app.Actor) *app.DocumentWriteContext
	canEditDocumentPage func(context.Context, app.Actor, string) (bool, error)
	knowledgeBaseAccess *wiring.KnowledgeBaseAccess
	documentViewAccess  *wiring.DocumentViewAccessResolver
	now                 func() time.Time
}

var _ knowledgev1connect.KnowledgeServiceHandler = (*KnowledgeBaseHandler)(nil)

// NewKnowledgeBaseHandler builds a handler over the PostgreSQL pool.
func NewKnowledgeBaseHandler(db *sql.DB) *KnowledgeBaseHandler {
	pageAccess := wiring.NewPageAccessResolver(db)
	return &KnowledgeBaseHandler{
		db: db,
		newStore: func(db *sql.DB, opts store.KnowledgeBaseStoreOptions) knowledgeBaseStore {
			return store.NewKnowledgeBaseStore(db, opts)
		},
		newDocumentStore: func(db *sql.DB, opts store.DocumentStoreOptions) documentStore {
			return store.NewDocumentStore(db, opts)
		},
		newHistoryStore: func(db *sql.DB, opts store.DocumentHistoryStoreOptions) documentHistoryStore {
			return store.NewDocumentHistoryStore(db, opts)
		},
		newWriteContext: func(actor app.Actor) *app.DocumentWriteContext {
			return wiring.NewDocumentWriteContext(db, actor)
		},
		canEditDocumentPage: pageAccess.CanEditPage,
		knowledgeBaseAccess: wiring.NewKnowledgeBaseAccess(db),
		documentViewAccess:  wiring.NewDocumentViewAccessResolver(db),
		now:                 time.Now,
	}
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

// CreateKnowledgeBase creates a knowledge base in the caller's scope and
// returns its generated id.
func (h *KnowledgeBaseHandler) CreateKnowledgeBase(ctx context.Context, req *connect.Request[knowledgev1.CreateKnowledgeBaseRequest]) (*connect.Response[knowledgev1.CreateKnowledgeBaseResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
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

	records, err := h.requestStore(actor).Query(ctx, options)
	if err != nil {
		return nil, mapStoreError(err)
	}
	messages, err := mapKnowledgeBaseRecords(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.ListKnowledgeBasesResponse{KnowledgeBases: messages}), nil
}

// UpdateKnowledgeBase patches the presentation fields of a visible knowledge
// base. Cover merges into the existing settings object.
func (h *KnowledgeBaseHandler) UpdateKnowledgeBase(ctx context.Context, req *connect.Request[knowledgev1.UpdateKnowledgeBaseRequest]) (*connect.Response[knowledgev1.UpdateKnowledgeBaseResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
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
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}

	st := h.requestStore(actor)
	records, err := st.Query(ctx, store.KnowledgeBaseQueryOptions{})
	if err != nil {
		return nil, mapStoreError(err)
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
	})
}
