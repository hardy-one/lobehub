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

// DocumentLikeHandler adapts DocumentLikeService RPCs to the workspace-scoped
// DocumentLikeStore through DocumentLikeService.
type DocumentLikeHandler struct {
	db  *sql.DB
	now func() time.Time
}

var _ knowledgev1connect.DocumentLikeServiceHandler = (*DocumentLikeHandler)(nil)

// NewDocumentLikeHandler builds a handler over the PostgreSQL pool.
func NewDocumentLikeHandler(db *sql.DB, opts ...SocialOption) *DocumentLikeHandler {
	cfg := newSocialConfig(opts...)
	return &DocumentLikeHandler{db: db, now: cfg.now}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *DocumentLikeHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return knowledgev1connect.NewDocumentLikeServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *DocumentLikeHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func (h *DocumentLikeHandler) service(actor *kernel.ActorContext) *app.DocumentLikeService {
	repo := store.NewDocumentLikeStore(h.db, store.DocumentLikeStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
		Clock:       h.now,
	})
	return app.NewDocumentLikeService(repo)
}

func (h *DocumentLikeHandler) validateLikeRequest(
	ctx context.Context,
	reqDocumentID string,
) (*kernel.ActorContext, string, error) {
	actor, err := socialWorkspaceActor(ctx, h != nil)
	if err != nil {
		return nil, "", err
	}
	if _, err := requireSocialWorkspace(actor); err != nil {
		return nil, "", err
	}
	documentID, ok := core.NormalizeDocumentCommentID(reqDocumentID)
	if !ok {
		return nil, "", invalidArgument("documentId is required")
	}
	return actor, documentID, nil
}

// Like likes one visible document idempotently.
func (h *DocumentLikeHandler) Like(
	ctx context.Context,
	req *connect.Request[knowledgev1.LikeRequest],
) (*connect.Response[knowledgev1.LikeResponse], error) {
	if h == nil {
		return nil, internalError()
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	actor, documentID, err := h.validateLikeRequest(ctx, req.Msg.GetDocumentId())
	if err != nil {
		return nil, err
	}
	if err := authorizeSocialDocumentView(ctx, h.db, h.now, actor, documentID); err != nil {
		return nil, err
	}
	result, err := h.service(actor).Like(ctx, documentID)
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	if result == nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.LikeResponse{
		Summary: mapDocumentLikeSummary(&result.Summary),
		Created: result.Created,
	}), nil
}

// Unlike withdraws the caller's like idempotently.
func (h *DocumentLikeHandler) Unlike(
	ctx context.Context,
	req *connect.Request[knowledgev1.UnlikeRequest],
) (*connect.Response[knowledgev1.UnlikeResponse], error) {
	if h == nil {
		return nil, internalError()
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	actor, documentID, err := h.validateLikeRequest(ctx, req.Msg.GetDocumentId())
	if err != nil {
		return nil, err
	}
	if err := authorizeSocialDocumentView(ctx, h.db, h.now, actor, documentID); err != nil {
		return nil, err
	}
	result, err := h.service(actor).Unlike(ctx, documentID)
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	if result == nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.UnlikeResponse{
		Summary: mapDocumentLikeSummary(&result.Summary),
		Removed: result.Removed,
	}), nil
}

// Summary returns the aggregate like state for a visible document.
func (h *DocumentLikeHandler) Summary(
	ctx context.Context,
	req *connect.Request[knowledgev1.SummaryRequest],
) (*connect.Response[knowledgev1.SummaryResponse], error) {
	if h == nil {
		return nil, internalError()
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	actor, documentID, err := h.validateLikeRequest(ctx, req.Msg.GetDocumentId())
	if err != nil {
		return nil, err
	}
	if err := authorizeSocialDocumentView(ctx, h.db, h.now, actor, documentID); err != nil {
		return nil, err
	}
	summary, err := h.service(actor).Summary(ctx, documentID)
	if err != nil {
		return nil, mapSocialStoreError(err)
	}
	if summary == nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.SummaryResponse{
		Summary: mapDocumentLikeSummary(summary),
	}), nil
}
