package api

import (
	"context"
	"database/sql"
	"strings"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
	knowledgecore "github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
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

// topicDocumentAccessScope derives the document provenance boundary from the
// server-injected Agent Share attribution. Ordinary callers see only ordinary
// documents; a visitor whose actor carries SpendOrigin.AgentShare is confined
// to that exact shareId / visitorUserId / topicId.
func topicDocumentAccessScope(
	actor *kernel.ActorContext,
	topicID string,
) (knowledgecore.DocumentAccessScope, error) {
	origin := actor.SpendOrigin()
	if origin == nil || origin.AgentShare == nil {
		return knowledgecore.OrdinaryDocumentAccessScope(), nil
	}
	share := origin.AgentShare
	if strings.TrimSpace(share.ShareID) == "" || strings.TrimSpace(share.VisitorUserID) == "" {
		return knowledgecore.DocumentAccessScope{}, invalidArgument("invalid agent share attribution")
	}
	topicID = strings.TrimSpace(topicID)
	if topicID == "" {
		return knowledgecore.DocumentAccessScope{}, invalidArgument("topicId is required for agent share scope")
	}
	return knowledgecore.AgentShareDocumentAccessScope(
		strings.TrimSpace(share.ShareID), topicID, strings.TrimSpace(share.VisitorUserID),
	), nil
}

func (h *TopicDocumentHandler) topicDocumentService(
	actor *kernel.ActorContext,
	topicID string,
) (*app.TopicDocumentService, error) {
	accessScope, err := topicDocumentAccessScope(actor, topicID)
	if err != nil {
		return nil, err
	}
	repo := store.NewTopicDocumentStore(h.db, store.TopicDocumentStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
		AccessScope: accessScope,
	})
	return app.NewTopicDocumentService(repo), nil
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
	service, err := h.topicDocumentService(actor, msg.GetTopicId())
	if err != nil {
		return nil, err
	}
	rec, err := service.Associate(ctx, msg.GetDocumentId(), msg.GetTopicId())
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

// CreateTopicDocument creates a topic document or reuses an existing verbatim
// twin (same title, body and equivalent kind).
func (h *TopicDocumentHandler) CreateTopicDocument(ctx context.Context, req *connect.Request[conversationv1.CreateTopicDocumentRequest]) (*connect.Response[conversationv1.CreateTopicDocumentResponse], error) {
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
	var fileType string
	if msg.Type != nil {
		if strings.TrimSpace(*msg.Type) == "" {
			return nil, invalidArgument("type must be non-empty")
		}
		fileType = *msg.Type
	}
	service, err := h.topicDocumentService(actor, msg.GetTopicId())
	if err != nil {
		return nil, err
	}
	result, err := service.Create(ctx, store.CreateTopicDocumentInput{
		TopicID:     msg.GetTopicId(),
		Title:       msg.GetTitle(),
		Content:     msg.GetContent(),
		Description: copyString(msg.Description),
		FileType:    fileType,
		Metadata:    structMap(msg.Metadata),
		Source:      msg.GetSource(),
		SourceType:  msg.GetSourceType(),
	})
	if err != nil {
		return nil, mapTopicDocumentStoreError(err)
	}
	document, err := topicDocumentRecordToProto(result.Document)
	if err != nil {
		return nil, internalError()
	}
	association, err := topicDocumentAssociationRecordToProto(result.Association)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.CreateTopicDocumentResponse{
		Document:    document,
		IsDuplicate: result.IsDuplicate,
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
	service, err := h.topicDocumentService(actor, msg.GetTopicId())
	if err != nil {
		return nil, err
	}
	deleted, err := service.Disassociate(ctx, msg.GetDocumentId(), msg.GetTopicId())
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
	service, err := h.topicDocumentService(actor, msg.GetTopicId())
	if err != nil {
		return nil, err
	}
	rec, err := service.GetAssociation(ctx, msg.GetDocumentId(), msg.GetTopicId())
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
	var cursor string
	if msg.Cursor != nil {
		if *msg.Cursor == "" {
			return nil, invalidArgument("cursor must be non-empty")
		}
		cursor = *msg.Cursor
	}
	var limit int
	if msg.Limit != nil {
		if *msg.Limit < 1 || *msg.Limit > store.MaxTopicDocumentListLimit {
			return nil, invalidArgument("limit must be between 1 and 200")
		}
		limit = int(*msg.Limit)
	}
	service, err := h.topicDocumentService(actor, msg.GetTopicId())
	if err != nil {
		return nil, err
	}
	page, err := service.ListByTopicPage(ctx, store.ListTopicDocumentsParams{
		TopicID:    msg.GetTopicId(),
		FilterType: filterType,
		Cursor:     cursor,
		Limit:      limit,
	})
	if err != nil {
		return nil, mapTopicDocumentStoreError(err)
	}
	items := make([]*conversationv1.TopicDocument, 0, len(page.Items))
	for _, rec := range page.Items {
		item, mapErr := topicDocumentRecordToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	resp := &conversationv1.ListTopicDocumentsResponse{
		Items: items,
		Total: page.Total,
	}
	if page.NextCursor != "" {
		next := page.NextCursor
		resp.NextCursor = &next
	}
	return connect.NewResponse(resp), nil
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
	scopeTopicID := ""
	if req.Msg.TopicId != nil {
		scopeTopicID = *req.Msg.TopicId
	}
	service, err := h.topicDocumentService(actor, scopeTopicID)
	if err != nil {
		return nil, err
	}
	topicIDs, err := service.ListTopicsForDocument(ctx, req.Msg.GetDocumentId())
	if err != nil {
		return nil, mapTopicDocumentStoreError(err)
	}
	return connect.NewResponse(&conversationv1.ListDocumentTopicsResponse{
		TopicIds: topicIDs,
	}), nil
}
