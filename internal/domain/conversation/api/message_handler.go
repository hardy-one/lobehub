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

// MessageHandler adapts the conversation ConversationService Message RPCs to
// the PostgreSQL MessageStore through the app MessageService. Actor and
// workspace scope come exclusively from the verified kernel.ActorContext;
// request messages never carry a caller identity. A new scoped store is
// constructed for every request.
type MessageHandler struct {
	db *sql.DB
}

// NewMessageHandler builds a message handler over the PostgreSQL pool.
func NewMessageHandler(db *sql.DB) *MessageHandler {
	return &MessageHandler{db: db}
}

func (h *MessageHandler) resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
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

func (h *MessageHandler) messageService(actor *kernel.ActorContext) *app.MessageService {
	repo := store.NewMessageStore(h.db, store.MessageStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
	})
	return app.NewMessageService(repo)
}

// GetMessageDetail returns one visible live message by id.
func (h *MessageHandler) GetMessageDetail(ctx context.Context, req *connect.Request[conversationv1.GetMessageDetailRequest]) (*connect.Response[conversationv1.GetMessageDetailResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := req.Msg.GetId()
	if strings.TrimSpace(id) == "" {
		return nil, invalidArgument("id is required")
	}
	rec, err := h.messageService(actor).FindByID(ctx, id)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	if rec == nil {
		return nil, messageNotFoundError()
	}
	relations, err := h.messageService(actor).Relations(ctx, []string{rec.ID})
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	message, err := messageRecordWithRelationsToProto(rec, relations[rec.ID])
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetMessageDetailResponse{Message: message}), nil
}

// GetMessagesByIds returns visible live messages among ids.
func (h *MessageHandler) GetMessagesByIds(ctx context.Context, req *connect.Request[conversationv1.GetMessagesByIdsRequest]) (*connect.Response[conversationv1.GetMessagesByIdsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.messageService(actor).FindByIDs(ctx, req.Msg.GetIds())
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	messages, err := messageRecordsWithRelationsToProto(ctx, h.messageService(actor), records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetMessagesByIdsResponse{Messages: messages}), nil
}

// GetMessages lists visible live messages through the baseline query filters.
func (h *MessageHandler) GetMessages(ctx context.Context, req *connect.Request[conversationv1.GetMessagesRequest]) (*connect.Response[conversationv1.GetMessagesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	params, err := messageQueryParamsFromProto(req.Msg)
	if err != nil {
		return nil, err
	}
	result, err := h.messageService(actor).Query(ctx, params)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	items, err := messageRecordsWithRelationsToProto(ctx, h.messageService(actor), result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetMessagesResponse{
		Items: items,
		Total: result.Total,
	}), nil
}

// GetMessagesBySessionId returns all visible live messages for a session.
func (h *MessageHandler) GetMessagesBySessionId(ctx context.Context, req *connect.Request[conversationv1.GetMessagesBySessionIdRequest]) (*connect.Response[conversationv1.GetMessagesBySessionIdResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.messageService(actor).QueryBySessionID(ctx, optionalStringPtr(req.Msg.SessionId))
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	messages, err := messageRecordsWithRelationsToProto(ctx, h.messageService(actor), records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetMessagesBySessionIdResponse{Messages: messages}), nil
}

// GetMessageByClientId returns the visible live message for a client id.
func (h *MessageHandler) GetMessageByClientId(ctx context.Context, req *connect.Request[conversationv1.GetMessageByClientIdRequest]) (*connect.Response[conversationv1.GetMessageByClientIdResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	clientID := strings.TrimSpace(req.Msg.GetClientId())
	if clientID == "" {
		return nil, invalidArgument("clientId is required")
	}
	rec, err := h.messageService(actor).FindByClientID(ctx, req.Msg.GetClientId())
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	if rec == nil {
		return nil, messageNotFoundError()
	}
	relations, err := h.messageService(actor).Relations(ctx, []string{rec.ID})
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	message, err := messageRecordWithRelationsToProto(rec, relations[rec.ID])
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetMessageByClientIdResponse{Message: message}), nil
}

// GetTopicMessageTree returns lightweight tree links for a topic.
func (h *MessageHandler) GetTopicMessageTree(ctx context.Context, req *connect.Request[conversationv1.GetTopicMessageTreeRequest]) (*connect.Response[conversationv1.GetTopicMessageTreeResponse], error) {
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
	nodes, err := h.messageService(actor).QueryTopicMessageTree(ctx, topicID, optionalStringPtr(req.Msg.ThreadId))
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.GetTopicMessageTreeResponse{
		Nodes: messageTreeNodesToProto(nodes),
	}), nil
}

// GetMessageChildren returns the visible live direct children of a message.
func (h *MessageHandler) GetMessageChildren(ctx context.Context, req *connect.Request[conversationv1.GetMessageChildrenRequest]) (*connect.Response[conversationv1.GetMessageChildrenResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	parentID := req.Msg.GetParentId()
	if strings.TrimSpace(parentID) == "" {
		return nil, invalidArgument("parentId is required")
	}
	records, err := h.messageService(actor).Children(ctx, parentID)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	messages, err := messageRecordsWithRelationsToProto(ctx, h.messageService(actor), records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetMessageChildrenResponse{Messages: messages}), nil
}

// CheckMessageDescendant reports whether descendant id sits under ancestor id.
func (h *MessageHandler) CheckMessageDescendant(ctx context.Context, req *connect.Request[conversationv1.CheckMessageDescendantRequest]) (*connect.Response[conversationv1.CheckMessageDescendantResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	topicID := strings.TrimSpace(req.Msg.GetTopicId())
	ancestorID := strings.TrimSpace(req.Msg.GetAncestorId())
	descendantID := strings.TrimSpace(req.Msg.GetDescendantId())
	if topicID == "" {
		return nil, invalidArgument("topicId is required")
	}
	if ancestorID == "" {
		return nil, invalidArgument("ancestorId is required")
	}
	if descendantID == "" {
		return nil, invalidArgument("descendantId is required")
	}
	isDescendant, err := h.messageService(actor).IsDescendantOf(ctx, topicID, ancestorID, descendantID)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.CheckMessageDescendantResponse{
		IsDescendant: isDescendant,
	}), nil
}

// CreateMessage creates one message in caller scope.
func (h *MessageHandler) CreateMessage(ctx context.Context, req *connect.Request[conversationv1.CreateMessageRequest]) (*connect.Response[conversationv1.CreateMessageResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	input, err := messageCreateInputFromProto(req.Msg.Input)
	if err != nil {
		return nil, err
	}
	rec, err := h.messageService(actor).Create(ctx, input)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	message, err := messageRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.CreateMessageResponse{Message: message}), nil
}

// BatchCreateMessages creates several messages atomically.
func (h *MessageHandler) BatchCreateMessages(ctx context.Context, req *connect.Request[conversationv1.BatchCreateMessagesRequest]) (*connect.Response[conversationv1.BatchCreateMessagesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	inputs := make([]store.CreateMessageInput, len(req.Msg.GetInputs()))
	for i, item := range req.Msg.GetInputs() {
		input, mapErr := messageCreateInputFromProto(item)
		if mapErr != nil {
			return nil, mapErr
		}
		inputs[i] = input
	}
	records, err := h.messageService(actor).BatchCreate(ctx, inputs)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	messages, err := messageRecordsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.BatchCreateMessagesResponse{Messages: messages}), nil
}

// UpdateMessage applies a partial update to one visible live message.
func (h *MessageHandler) UpdateMessage(ctx context.Context, req *connect.Request[conversationv1.UpdateMessageRequest]) (*connect.Response[conversationv1.UpdateMessageResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := req.Msg.GetId()
	if strings.TrimSpace(id) == "" {
		return nil, invalidArgument("id is required")
	}
	patch, err := messageUpdateFromProto(req.Msg.Value)
	if err != nil {
		return nil, err
	}
	rec, err := h.messageService(actor).Update(ctx, id, patch)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	if rec == nil {
		return nil, messageNotFoundError()
	}
	message, err := messageRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateMessageResponse{Message: message}), nil
}

// UpdateMessageMetadata merges a metadata patch into one visible live message.
func (h *MessageHandler) UpdateMessageMetadata(ctx context.Context, req *connect.Request[conversationv1.UpdateMessageMetadataRequest]) (*connect.Response[conversationv1.UpdateMessageMetadataResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := req.Msg.GetId()
	if strings.TrimSpace(id) == "" {
		return nil, invalidArgument("id is required")
	}
	if req.Msg.Metadata == nil {
		return nil, invalidArgument("metadata is required")
	}
	rec, err := h.messageService(actor).UpdateMetadata(ctx, id, req.Msg.Metadata.AsMap())
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	if rec == nil {
		return nil, messageNotFoundError()
	}
	message, err := messageRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateMessageMetadataResponse{Message: message}), nil
}

// DeleteMessage hard-deletes one visible live message.
func (h *MessageHandler) DeleteMessage(ctx context.Context, req *connect.Request[conversationv1.DeleteMessageRequest]) (*connect.Response[conversationv1.DeleteMessageResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := req.Msg.GetId()
	if strings.TrimSpace(id) == "" {
		return nil, invalidArgument("id is required")
	}
	deleted, err := h.messageService(actor).Delete(ctx, id)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	if deleted == 0 {
		return nil, messageNotFoundError()
	}
	return connect.NewResponse(&conversationv1.DeleteMessageResponse{Deleted: deleted}), nil
}

// DeleteMessages hard-deletes the visible live messages among ids.
func (h *MessageHandler) DeleteMessages(ctx context.Context, req *connect.Request[conversationv1.DeleteMessagesRequest]) (*connect.Response[conversationv1.DeleteMessagesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	deleted, err := h.messageService(actor).DeleteMany(ctx, req.Msg.GetIds())
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.DeleteMessagesResponse{Deleted: deleted}), nil
}

// DeleteAllMessages hard-deletes every live message visible in caller scope.
func (h *MessageHandler) DeleteAllMessages(ctx context.Context, req *connect.Request[conversationv1.DeleteAllMessagesRequest]) (*connect.Response[conversationv1.DeleteAllMessagesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	deleted, err := h.messageService(actor).DeleteAll(ctx)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.DeleteAllMessagesResponse{Deleted: deleted}), nil
}

// SoftDeleteMessages moves the visible live messages among ids to the recycle
// bin and returns the stamped entries.
func (h *MessageHandler) SoftDeleteMessages(ctx context.Context, req *connect.Request[conversationv1.SoftDeleteMessagesRequest]) (*connect.Response[conversationv1.SoftDeleteMessagesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	entries, err := h.messageService(actor).SoftDelete(
		ctx, req.Msg.GetIds(), store.MessageSoftDeleteOptions{},
	)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.SoftDeleteMessagesResponse{
		Messages: softDeletedMessagesToProto(entries),
	}), nil
}

// RestoreMessages restores trashed messages in caller scope.
func (h *MessageHandler) RestoreMessages(ctx context.Context, req *connect.Request[conversationv1.RestoreMessagesRequest]) (*connect.Response[conversationv1.RestoreMessagesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	entries, err := restoreEntriesFromProto(req.Msg.GetEntries())
	if err != nil {
		return nil, err
	}
	records, err := h.messageService(actor).Restore(ctx, entries)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	messages, err := messageRecordsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.RestoreMessagesResponse{Messages: messages}), nil
}

// ListTrashedMessages returns trashed messages in caller scope by id.
func (h *MessageHandler) ListTrashedMessages(ctx context.Context, req *connect.Request[conversationv1.ListTrashedMessagesRequest]) (*connect.Response[conversationv1.ListTrashedMessagesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.messageService(actor).FindTrashedByIDs(ctx, req.Msg.GetIds())
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	messages, err := messageRecordsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListTrashedMessagesResponse{Messages: messages}), nil
}

// PurgeMessages permanently deletes trashed messages in caller scope.
func (h *MessageHandler) PurgeMessages(ctx context.Context, req *connect.Request[conversationv1.PurgeMessagesRequest]) (*connect.Response[conversationv1.PurgeMessagesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	removed, err := h.messageService(actor).Purge(ctx, req.Msg.GetIds())
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.PurgeMessagesResponse{RemovedIds: removed}), nil
}
