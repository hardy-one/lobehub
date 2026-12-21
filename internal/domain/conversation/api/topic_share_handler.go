package api

import (
	"context"
	"database/sql"
	"strings"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// TopicShareHandler adapts the conversation ConversationService TopicShare RPCs
// to the PostgreSQL TopicShareStore through the app TopicShareService. Actor
// and workspace scope come exclusively from the verified kernel.ActorContext.
type TopicShareHandler struct {
	db *sql.DB
}

// NewTopicShareHandler builds a handler over the PostgreSQL pool.
func NewTopicShareHandler(db *sql.DB) *TopicShareHandler {
	return &TopicShareHandler{db: db}
}

func (h *TopicShareHandler) resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
	if h == nil {
		return nil, internalError()
	}
	actor, ok := kernel.ActorContextFrom(ctx)
	if !ok || actor == nil || actor.UserID() == "" ||
		actor.PrincipalType() == kernel.PrincipalAnonymous || !actor.PrincipalType().IsValid() {
		return nil, unauthenticatedError()
	}
	return actor, nil
}

func (h *TopicShareHandler) topicShareService(actor *kernel.ActorContext) *app.TopicShareService {
	repo := store.NewTopicShareStore(h.db, store.TopicShareStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
	})
	return app.NewTopicShareService(repo)
}

// EnableTopicShare creates or returns the existing share for a topic.
func (h *TopicShareHandler) EnableTopicShare(ctx context.Context, req *connect.Request[conversationv1.EnableTopicShareRequest]) (*connect.Response[conversationv1.EnableTopicShareResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	topicID := req.Msg.GetTopicId()
	if strings.TrimSpace(topicID) == "" {
		return nil, invalidArgument("topicId is required")
	}
	var visibility *string
	if req.Msg.Visibility != nil {
		mapped, mapErr := topicShareVisibilityFromProto(*req.Msg.Visibility)
		if mapErr != nil {
			return nil, mapErr
		}
		visibility = &mapped
	}
	rec, err := h.topicShareService(actor).Enable(ctx, topicID, visibility)
	if err != nil {
		return nil, mapTopicShareStoreError(err)
	}
	if rec == nil {
		return nil, topicShareNotFoundError()
	}
	share, err := topicShareRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.EnableTopicShareResponse{Share: share}), nil
}

// DisableTopicShare deletes the share row for a topic.
func (h *TopicShareHandler) DisableTopicShare(ctx context.Context, req *connect.Request[conversationv1.DisableTopicShareRequest]) (*connect.Response[conversationv1.DisableTopicShareResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	topicID := req.Msg.GetTopicId()
	if strings.TrimSpace(topicID) == "" {
		return nil, invalidArgument("topicId is required")
	}
	deleted, err := h.topicShareService(actor).DeleteByTopicID(ctx, topicID)
	if err != nil {
		return nil, mapTopicShareStoreError(err)
	}
	return connect.NewResponse(&conversationv1.DisableTopicShareResponse{Deleted: deleted}), nil
}

// GetTopicShare returns the share row for a visible topic.
func (h *TopicShareHandler) GetTopicShare(ctx context.Context, req *connect.Request[conversationv1.GetTopicShareRequest]) (*connect.Response[conversationv1.GetTopicShareResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	topicID := req.Msg.GetTopicId()
	if strings.TrimSpace(topicID) == "" {
		return nil, invalidArgument("topicId is required")
	}
	rec, err := h.topicShareService(actor).GetByTopicID(ctx, topicID)
	if err != nil {
		return nil, mapTopicShareStoreError(err)
	}
	if rec == nil {
		return nil, topicShareNotFoundError()
	}
	share, err := topicShareRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetTopicShareResponse{Share: share}), nil
}

// UpdateTopicShareVisibility updates the share visibility for a visible topic.
func (h *TopicShareHandler) UpdateTopicShareVisibility(ctx context.Context, req *connect.Request[conversationv1.UpdateTopicShareVisibilityRequest]) (*connect.Response[conversationv1.UpdateTopicShareVisibilityResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	topicID := req.Msg.GetTopicId()
	if strings.TrimSpace(topicID) == "" {
		return nil, invalidArgument("topicId is required")
	}
	visibility, err := topicShareVisibilityFromProto(req.Msg.GetVisibility())
	if err != nil {
		return nil, err
	}
	rec, err := h.topicShareService(actor).UpdateVisibility(ctx, topicID, &visibility)
	if err != nil {
		return nil, mapTopicShareStoreError(err)
	}
	if rec == nil {
		return nil, topicShareNotFoundError()
	}
	share, err := topicShareRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateTopicShareVisibilityResponse{Share: share}), nil
}

// GetTopicShareAccess resolves public-link access metadata for a share.
func (h *TopicShareHandler) GetTopicShareAccess(ctx context.Context, req *connect.Request[conversationv1.GetTopicShareAccessRequest]) (*connect.Response[conversationv1.GetTopicShareAccessResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	shareID := req.Msg.GetShareId()
	if strings.TrimSpace(shareID) == "" {
		return nil, invalidArgument("shareId is required")
	}
	rec, err := h.topicShareService(actor).ResolveAccess(ctx, shareID, actor.UserID())
	if err != nil {
		return nil, mapTopicShareStoreError(err)
	}
	if rec == nil {
		return nil, topicShareNotFoundError()
	}
	metadata, err := topicShareAccessRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetTopicShareAccessResponse{Metadata: metadata}), nil
}

// RecordTopicShareView increments the accessible share's page view count.
func (h *TopicShareHandler) RecordTopicShareView(ctx context.Context, req *connect.Request[conversationv1.RecordTopicShareViewRequest]) (*connect.Response[conversationv1.RecordTopicShareViewResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	shareID := req.Msg.GetShareId()
	if strings.TrimSpace(shareID) == "" {
		return nil, invalidArgument("shareId is required")
	}
	rec, err := h.topicShareService(actor).RecordView(ctx, shareID, actor.UserID())
	if err != nil {
		return nil, mapTopicShareStoreError(err)
	}
	if rec == nil {
		return nil, topicShareNotFoundError()
	}
	share, err := topicShareRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.RecordTopicShareViewResponse{Share: share}), nil
}
