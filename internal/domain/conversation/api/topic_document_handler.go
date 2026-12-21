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

// TopicDocumentHandler adapts the ConversationService TopicDocument RPCs to
// the PostgreSQL TopicDocumentStore through the app TopicDocumentService.
// Actor and workspace scope come exclusively from kernel.ActorContext.
type TopicDocumentHandler struct {
	db *sql.DB
}

// NewTopicDocumentHandler builds a handler over the PostgreSQL pool.
func NewTopicDocumentHandler(db *sql.DB) *TopicDocumentHandler {
	return &TopicDocumentHandler{db: db}
}

func (h *TopicDocumentHandler) resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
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

func (h *TopicDocumentHandler) topicDocumentService(actor *kernel.ActorContext) *app.TopicDocumentService {
	repo := store.NewTopicDocumentStore(h.db, store.TopicDocumentStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
	})
	return app.NewTopicDocumentService(repo)
}

// AssociateTopicDocument attaches a visible document to a visible topic.
func (h *TopicDocumentHandler) AssociateTopicDocument(ctx context.Context, req *connect.Request[conversationv1.AssociateTopicDocumentRequest]) (*connect.Response[conversationv1.AssociateTopicDocumentResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if strings.TrimSpace(msg.GetTopicId()) == "" {
		return nil, invalidArgument("topicId is required")
	}
	if strings.TrimSpace(msg.GetDocumentId()) == "" {
		return nil, invalidArgument("documentId is required")
	}
	rec, err := h.topicDocumentService(actor).Associate(ctx, msg.GetDocumentId(), msg.GetTopicId())
	if err != nil {
		return nil, mapTopicDocumentStoreError(err)
	}
	association, err := topicDocumentAssociationRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.AssociateTopicDocumentResponse{
		Association: association,
	}), nil
}

// DisassociateTopicDocument removes one document-topic association.
func (h *TopicDocumentHandler) DisassociateTopicDocument(ctx context.Context, req *connect.Request[conversationv1.DisassociateTopicDocumentRequest]) (*connect.Response[conversationv1.DisassociateTopicDocumentResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if strings.TrimSpace(msg.GetTopicId()) == "" {
		return nil, invalidArgument("topicId is required")
	}
	if strings.TrimSpace(msg.GetDocumentId()) == "" {
		return nil, invalidArgument("documentId is required")
	}
	deleted, err := h.topicDocumentService(actor).Disassociate(ctx, msg.GetDocumentId(), msg.GetTopicId())
	if err != nil {
		return nil, mapTopicDocumentStoreError(err)
	}
	return connect.NewResponse(&conversationv1.DisassociateTopicDocumentResponse{Deleted: deleted}), nil
}

// GetTopicDocument returns one visible document-topic association.
func (h *TopicDocumentHandler) GetTopicDocument(ctx context.Context, req *connect.Request[conversationv1.GetTopicDocumentRequest]) (*connect.Response[conversationv1.GetTopicDocumentResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if strings.TrimSpace(msg.GetTopicId()) == "" {
		return nil, invalidArgument("topicId is required")
	}
	if strings.TrimSpace(msg.GetDocumentId()) == "" {
		return nil, invalidArgument("documentId is required")
	}
	rec, err := h.topicDocumentService(actor).GetAssociation(ctx, msg.GetDocumentId(), msg.GetTopicId())
	if err != nil {
		return nil, mapTopicDocumentStoreError(err)
	}
	if rec == nil {
		return nil, topicDocumentNotFoundError()
	}
	association, err := topicDocumentAssociationRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetTopicDocumentResponse{
		Association: association,
	}), nil
}

// ListTopicDocuments lists documents associated with a visible topic.
func (h *TopicDocumentHandler) ListTopicDocuments(ctx context.Context, req *connect.Request[conversationv1.ListTopicDocumentsRequest]) (*connect.Response[conversationv1.ListTopicDocumentsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if strings.TrimSpace(msg.GetTopicId()) == "" {
		return nil, invalidArgument("topicId is required")
	}
	var filterType *string
	if msg.Type != nil {
		if strings.TrimSpace(*msg.Type) == "" {
			return nil, invalidArgument("type must be non-empty")
		}
		filterType = copyString(msg.Type)
	}
	records, err := h.topicDocumentService(actor).ListByTopic(ctx, msg.GetTopicId(), filterType)
	if err != nil {
		return nil, mapTopicDocumentStoreError(err)
	}
	items := make([]*conversationv1.TopicDocument, 0, len(records))
	for _, rec := range records {
		item, mapErr := topicDocumentRecordToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&conversationv1.ListTopicDocumentsResponse{
		Items: items,
		Total: int64(len(items)),
	}), nil
}

// ListDocumentTopics lists visible topic ids associated with a document.
func (h *TopicDocumentHandler) ListDocumentTopics(ctx context.Context, req *connect.Request[conversationv1.ListDocumentTopicsRequest]) (*connect.Response[conversationv1.ListDocumentTopicsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if strings.TrimSpace(req.Msg.GetDocumentId()) == "" {
		return nil, invalidArgument("documentId is required")
	}
	topicIDs, err := h.topicDocumentService(actor).ListTopicsForDocument(ctx, req.Msg.GetDocumentId())
	if err != nil {
		return nil, mapTopicDocumentStoreError(err)
	}
	return connect.NewResponse(&conversationv1.ListDocumentTopicsResponse{
		TopicIds: topicIDs,
	}), nil
}
