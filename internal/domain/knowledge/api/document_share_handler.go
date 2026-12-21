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
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// DocumentShareHandler adapts DocumentShareService RPCs to the scoped
// DocumentShareStore through DocumentShareService.
type DocumentShareHandler struct {
	db  *sql.DB
	now func() time.Time
	ttl time.Duration
}

var _ knowledgev1connect.DocumentShareServiceHandler = (*DocumentShareHandler)(nil)

// NewDocumentShareHandler builds a handler over the PostgreSQL pool.
func NewDocumentShareHandler(db *sql.DB, opts ...SocialOption) *DocumentShareHandler {
	cfg := newSocialConfig(opts...)
	return &DocumentShareHandler{db: db, now: cfg.now, ttl: cfg.shareTTL}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *DocumentShareHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return knowledgev1connect.NewDocumentShareServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *DocumentShareHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func (h *DocumentShareHandler) service(actor *kernel.ActorContext) *app.DocumentShareService {
	userID := ""
	var workspaceID *string
	if actor != nil {
		userID = actor.UserID()
		workspaceID = workspaceIDOption(actor)
	}
	repo := store.NewDocumentShareStore(h.db, store.DocumentShareStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       h.now,
		ShareTTL:    h.ttl,
	})
	return app.NewDocumentShareService(repo)
}

// CreateDocumentShare creates or returns the existing share for a visible
// document.
func (h *DocumentShareHandler) CreateDocumentShare(
	ctx context.Context,
	req *connect.Request[knowledgev1.CreateDocumentShareRequest],
) (*connect.Response[knowledgev1.CreateDocumentShareResponse], error) {
	if h == nil {
		return nil, internalError()
	}
	actor, err := socialWorkspaceActor(ctx, true)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	documentID, ok := core.NormalizeDocumentCommentID(req.Msg.GetDocumentId())
	if !ok {
		return nil, invalidArgument("documentId is required")
	}
	var visibility *string
	if req.Msg.Visibility != nil {
		mapped, mapErr := mapDocumentShareVisibilityToStore(req.Msg.GetVisibility())
		if mapErr != nil {
			return nil, mapErr
		}
		visibility = &mapped
	}
	var permission *string
	if req.Msg.Permission != nil {
		mapped, mapErr := mapDocumentSharePermissionToStore(req.Msg.GetPermission())
		if mapErr != nil {
			return nil, mapErr
		}
		permission = &mapped
	}
	result, err := h.service(actor).CreateShare(ctx, documentID, visibility, permission)
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	if result == nil || result.Share == nil {
		return nil, internalError()
	}
	share, err := mapDocumentShareRecord(result.Share)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.CreateDocumentShareResponse{
		Share:   share,
		Created: result.Created,
	}), nil
}

// GetDocumentShare returns share settings for a visible document.
func (h *DocumentShareHandler) GetDocumentShare(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetDocumentShareRequest],
) (*connect.Response[knowledgev1.GetDocumentShareResponse], error) {
	if h == nil {
		return nil, internalError()
	}
	actor, err := socialWorkspaceActor(ctx, true)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	documentID, ok := core.NormalizeDocumentCommentID(req.Msg.GetDocumentId())
	if !ok {
		return nil, invalidArgument("documentId is required")
	}
	rec, err := h.service(actor).GetShare(ctx, documentID)
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	if rec == nil {
		return nil, mapSocialStoreError(store.ErrDocumentShareNotFound)
	}
	share, err := mapDocumentShareRecord(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.GetDocumentShareResponse{Share: share}), nil
}

// UpdateDocumentShare updates visibility and/or permission of an existing
// share.
func (h *DocumentShareHandler) UpdateDocumentShare(
	ctx context.Context,
	req *connect.Request[knowledgev1.UpdateDocumentShareRequest],
) (*connect.Response[knowledgev1.UpdateDocumentShareResponse], error) {
	if h == nil {
		return nil, internalError()
	}
	actor, err := socialWorkspaceActor(ctx, true)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	documentID, ok := core.NormalizeDocumentCommentID(req.Msg.GetDocumentId())
	if !ok {
		return nil, invalidArgument("documentId is required")
	}
	if req.Msg.Visibility == nil && req.Msg.Permission == nil {
		return nil, invalidArgument("at least one field is required")
	}
	var visibility *string
	if req.Msg.Visibility != nil {
		mapped, mapErr := mapDocumentShareVisibilityToStore(req.Msg.GetVisibility())
		if mapErr != nil {
			return nil, mapErr
		}
		visibility = &mapped
	}
	var permission *string
	if req.Msg.Permission != nil {
		mapped, mapErr := mapDocumentSharePermissionToStore(req.Msg.GetPermission())
		if mapErr != nil {
			return nil, mapErr
		}
		permission = &mapped
	}
	rec, err := h.service(actor).UpdateShare(ctx, documentID, visibility, permission)
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	if rec == nil {
		return nil, mapSocialStoreError(store.ErrDocumentShareNotFound)
	}
	share, err := mapDocumentShareRecord(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.UpdateDocumentShareResponse{Share: share}), nil
}

// DeleteDocumentShare deletes the share row in caller scope.
func (h *DocumentShareHandler) DeleteDocumentShare(
	ctx context.Context,
	req *connect.Request[knowledgev1.DeleteDocumentShareRequest],
) (*connect.Response[knowledgev1.DeleteDocumentShareResponse], error) {
	if h == nil {
		return nil, internalError()
	}
	actor, err := socialWorkspaceActor(ctx, true)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	documentID, ok := core.NormalizeDocumentCommentID(req.Msg.GetDocumentId())
	if !ok {
		return nil, invalidArgument("documentId is required")
	}
	deleted, err := h.service(actor).DeleteShare(ctx, documentID)
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	return connect.NewResponse(&knowledgev1.DeleteDocumentShareResponse{Deleted: deleted}), nil
}

// GetSharedDocument resolves a public shared document by document id.
func (h *DocumentShareHandler) GetSharedDocument(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetSharedDocumentRequest],
) (*connect.Response[knowledgev1.GetSharedDocumentResponse], error) {
	if h == nil {
		return nil, internalError()
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	documentID, ok := core.NormalizeDocumentCommentID(req.Msg.GetDocumentId())
	if !ok {
		return nil, invalidArgument("documentId is required")
	}
	accessUserID := optionalActorUserID(ctx)
	rec, err := h.service(nil).GetSharedDocument(ctx, documentID, accessUserID)
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	if rec == nil {
		return nil, internalError()
	}
	document, err := mapSharedDocumentRecord(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.GetSharedDocumentResponse{Document: document}), nil
}
