package api

import (
	"context"
	"database/sql"
	"net/http"
	"strings"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const maxTopicQueryPageSize = 100

// TopicHandler adapts the conversation ConversationService Topic RPCs to the
// PostgreSQL TopicStore. Actor and workspace scope come exclusively from the
// kernel.ActorContext injected into the request context by the edge authn
// layer; request messages never carry a caller identity. A new scoped store is
// constructed for every request.
type TopicHandler struct {
	db *sql.DB
}

var _ conversationv1connect.ConversationServiceHandler = (*TopicHandler)(nil)

// NewTopicHandler builds a handler over the PostgreSQL pool.
func NewTopicHandler(db *sql.DB) *TopicHandler {
	return &TopicHandler{db: db}
}

// Handler returns the ConnectRPC mount path and HTTP handler for this service.
func (h *TopicHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return conversationv1connect.NewConversationServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *TopicHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// resolveActor obtains the verified actor from the authn-injected context.
func (h *TopicHandler) resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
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

func workspaceIDOption(actor *kernel.ActorContext) *string {
	if actor == nil {
		return nil
	}
	if workspaceID := strings.TrimSpace(actor.WorkspaceID()); workspaceID != "" {
		return &workspaceID
	}
	return nil
}

func (h *TopicHandler) topicStore(actor *kernel.ActorContext) *store.TopicStore {
	return store.NewTopicStore(h.db, store.TopicStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
	})
}

func optionalStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

// GetTopicDetail returns one visible live topic by id.
func (h *TopicHandler) GetTopicDetail(ctx context.Context, req *connect.Request[conversationv1.GetTopicDetailRequest]) (*connect.Response[conversationv1.GetTopicDetailResponse], error) {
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

	rec, err := h.topicStore(actor).FindByID(ctx, id)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	if rec == nil {
		return nil, topicNotFoundError()
	}
	topic, err := topicRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetTopicDetailResponse{Topic: topic}), nil
}

// GetTopics lists topics visible in caller scope.
func (h *TopicHandler) GetTopics(ctx context.Context, req *connect.Request[conversationv1.GetTopicsRequest]) (*connect.Response[conversationv1.GetTopicsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg

	params := store.QueryTopicsParams{
		OpenedByTopicID: optionalStringPtr(msg.OpenedByTopicId),
		AgentID:         optionalStringPtr(msg.AgentId),
		GroupID:         optionalStringPtr(msg.GroupId),
		ContainerID:     optionalStringPtr(msg.ContainerId),
		EditingAgentID:  optionalStringPtr(msg.EditingAgentId),
		EditingGroupID:  optionalStringPtr(msg.EditingGroupId),
		IsInbox:         msg.GetIsInbox(),
		LegacySessionID: optionalStringPtr(msg.LegacySessionId),
		OnlyMine:        msg.GetOnlyMine(),
		Favorite:        copyBool(msg.Favorite),
		Triggers:        copyStrings(msg.GetTriggers()),
		IncludeTriggers: copyStrings(msg.GetIncludeTriggers()),
		ExcludeTriggers: copyStrings(msg.GetExcludeTriggers()),
		Current:         int(msg.GetCurrent()),
		PageSize:        int(msg.GetPageSize()),
	}
	if msg.OpenedByAgentIds != nil {
		// Preserve the present-empty distinction of the store contract.
		values := make([]string, len(msg.OpenedByAgentIds.GetValues()))
		copy(values, msg.OpenedByAgentIds.GetValues())
		params.OpenedByAgentIDs = values
	}
	statuses, err := topicStatusesFromProto(msg.GetStatuses())
	if err != nil {
		return nil, err
	}
	params.Statuses = statuses
	excludeStatuses, err := topicStatusesFromProto(msg.GetExcludeStatuses())
	if err != nil {
		return nil, err
	}
	params.ExcludeStatuses = excludeStatuses
	sortBy, err := topicSortByFromProto(msg.SortBy)
	if err != nil {
		return nil, err
	}
	params.SortBy = sortBy
	if msg.Current != nil && *msg.Current < 0 {
		return nil, invalidArgument("current must be non-negative")
	}
	if msg.PageSize != nil {
		if *msg.PageSize < 0 {
			return nil, invalidArgument("pageSize must be non-negative")
		}
		if *msg.PageSize > maxTopicQueryPageSize {
			return nil, invalidArgument("pageSize must be at most 100")
		}
	}

	result, err := h.topicStore(actor).Query(ctx, params)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	items, err := topicRecordsToProto(result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetTopicsResponse{
		Items: items,
		Total: result.Total,
	}), nil
}

// GetTopicsByIds returns visible live topics among ids.
func (h *TopicHandler) GetTopicsByIds(ctx context.Context, req *connect.Request[conversationv1.GetTopicsByIdsRequest]) (*connect.Response[conversationv1.GetTopicsByIdsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.topicStore(actor).FindByIDs(ctx, req.Msg.GetIds())
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	topics, err := topicRecordsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetTopicsByIdsResponse{Topics: topics}), nil
}

// CreateTopic creates one topic in caller scope.
func (h *TopicHandler) CreateTopic(ctx context.Context, req *connect.Request[conversationv1.CreateTopicRequest]) (*connect.Response[conversationv1.CreateTopicResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	input, err := topicCreateInputFromProto(req.Msg.Input)
	if err != nil {
		return nil, err
	}
	rec, err := h.topicStore(actor).Create(ctx, input)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	topic, err := topicRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.CreateTopicResponse{Topic: topic}), nil
}

// BatchCreateTopics creates several topics atomically.
func (h *TopicHandler) BatchCreateTopics(ctx context.Context, req *connect.Request[conversationv1.BatchCreateTopicsRequest]) (*connect.Response[conversationv1.BatchCreateTopicsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	inputs := make([]store.CreateTopicInput, len(req.Msg.GetInputs()))
	for i, item := range req.Msg.GetInputs() {
		input, err := topicCreateInputFromProto(item)
		if err != nil {
			return nil, err
		}
		inputs[i] = input
	}
	records, err := h.topicStore(actor).BatchCreate(ctx, inputs)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	topics, err := topicRecordsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.BatchCreateTopicsResponse{Topics: topics}), nil
}

// UpdateTopic applies a partial update to one visible live topic.
func (h *TopicHandler) UpdateTopic(ctx context.Context, req *connect.Request[conversationv1.UpdateTopicRequest]) (*connect.Response[conversationv1.UpdateTopicResponse], error) {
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
	patch, err := topicUpdateFromProto(req.Msg.Value)
	if err != nil {
		return nil, err
	}
	rec, err := h.topicStore(actor).Update(ctx, id, patch)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	if rec == nil {
		return nil, topicNotFoundError()
	}
	topic, err := topicRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateTopicResponse{Topic: topic}), nil
}

// UpdateTopicMetadata merges a metadata patch into one visible live topic.
func (h *TopicHandler) UpdateTopicMetadata(ctx context.Context, req *connect.Request[conversationv1.UpdateTopicMetadataRequest]) (*connect.Response[conversationv1.UpdateTopicMetadataResponse], error) {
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
	rec, err := h.topicStore(actor).UpdateMetadata(ctx, id, req.Msg.Metadata.AsMap())
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	if rec == nil {
		return nil, topicNotFoundError()
	}
	topic, err := topicRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateTopicMetadataResponse{Topic: topic}), nil
}

// MarkTopicRead clears an unread topic to active.
func (h *TopicHandler) MarkTopicRead(ctx context.Context, req *connect.Request[conversationv1.MarkTopicReadRequest]) (*connect.Response[conversationv1.MarkTopicReadResponse], error) {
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
	s := h.topicStore(actor)
	rec, err := s.MarkRead(ctx, id)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	if rec != nil {
		topic, err := topicRecordToProto(rec)
		if err != nil {
			return nil, internalError()
		}
		return connect.NewResponse(&conversationv1.MarkTopicReadResponse{
			Cleared: true,
			Topic:   topic,
		}), nil
	}
	// Distinguish "visible but no longer unread" from "missing/invisible" so
	// out-of-scope ids cannot be probed as a silent success.
	visible, err := s.FindByID(ctx, id)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	if visible == nil {
		return nil, topicNotFoundError()
	}
	return connect.NewResponse(&conversationv1.MarkTopicReadResponse{Cleared: false}), nil
}

// DeleteTopic hard-deletes one visible live topic.
func (h *TopicHandler) DeleteTopic(ctx context.Context, req *connect.Request[conversationv1.DeleteTopicRequest]) (*connect.Response[conversationv1.DeleteTopicResponse], error) {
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
	deleted, err := h.topicStore(actor).Delete(ctx, id)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	if deleted == 0 {
		return nil, topicNotFoundError()
	}
	return connect.NewResponse(&conversationv1.DeleteTopicResponse{Deleted: deleted}), nil
}

// BatchDeleteTopics hard-deletes the visible live topics among ids.
func (h *TopicHandler) BatchDeleteTopics(ctx context.Context, req *connect.Request[conversationv1.BatchDeleteTopicsRequest]) (*connect.Response[conversationv1.BatchDeleteTopicsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	deleted, err := h.topicStore(actor).BatchDelete(ctx, req.Msg.GetIds())
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	return connect.NewResponse(&conversationv1.BatchDeleteTopicsResponse{Deleted: deleted}), nil
}

// DeleteAllTopics hard-deletes every live topic created by the caller.
func (h *TopicHandler) DeleteAllTopics(ctx context.Context, req *connect.Request[conversationv1.DeleteAllTopicsRequest]) (*connect.Response[conversationv1.DeleteAllTopicsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	deleted, err := h.topicStore(actor).DeleteAll(ctx)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	return connect.NewResponse(&conversationv1.DeleteAllTopicsResponse{Deleted: deleted}), nil
}

// BatchDeleteTopicsBySessionId hard-deletes live topics attached to a session.
func (h *TopicHandler) BatchDeleteTopicsBySessionId(ctx context.Context, req *connect.Request[conversationv1.BatchDeleteTopicsBySessionIdRequest]) (*connect.Response[conversationv1.BatchDeleteTopicsBySessionIdResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	restrictToCreator, err := restrictToCreatorFromScope(req.Msg.GetScope())
	if err != nil {
		return nil, err
	}
	deleted, err := h.topicStore(actor).BatchDeleteBySessionID(
		ctx, optionalStringPtr(req.Msg.SessionId), restrictToCreator,
	)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	return connect.NewResponse(&conversationv1.BatchDeleteTopicsBySessionIdResponse{Deleted: deleted}), nil
}

// BatchDeleteTopicsByGroupId hard-deletes live topics attached to a group.
func (h *TopicHandler) BatchDeleteTopicsByGroupId(ctx context.Context, req *connect.Request[conversationv1.BatchDeleteTopicsByGroupIdRequest]) (*connect.Response[conversationv1.BatchDeleteTopicsByGroupIdResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	restrictToCreator, err := restrictToCreatorFromScope(req.Msg.GetScope())
	if err != nil {
		return nil, err
	}
	deleted, err := h.topicStore(actor).BatchDeleteByGroupID(
		ctx, optionalStringPtr(req.Msg.GroupId), restrictToCreator,
	)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	return connect.NewResponse(&conversationv1.BatchDeleteTopicsByGroupIdResponse{Deleted: deleted}), nil
}

// BatchDeleteTopicsByAgentId hard-deletes live topics attached to an agent.
func (h *TopicHandler) BatchDeleteTopicsByAgentId(ctx context.Context, req *connect.Request[conversationv1.BatchDeleteTopicsByAgentIdRequest]) (*connect.Response[conversationv1.BatchDeleteTopicsByAgentIdResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	agentID := req.Msg.GetAgentId()
	if strings.TrimSpace(agentID) == "" {
		return nil, invalidArgument("agentId is required")
	}
	restrictToCreator, err := restrictToCreatorFromScope(req.Msg.GetScope())
	if err != nil {
		return nil, err
	}
	deleted, err := h.topicStore(actor).BatchDeleteByAgentID(ctx, agentID, restrictToCreator)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	return connect.NewResponse(&conversationv1.BatchDeleteTopicsByAgentIdResponse{Deleted: deleted}), nil
}

// SoftDeleteTopics moves the visible live topics among ids to the recycle bin.
func (h *TopicHandler) SoftDeleteTopics(ctx context.Context, req *connect.Request[conversationv1.SoftDeleteTopicsRequest]) (*connect.Response[conversationv1.SoftDeleteTopicsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	restrictToCreator, err := restrictToCreatorFromScope(req.Msg.GetScope())
	if err != nil {
		return nil, err
	}
	records, err := h.topicStore(actor).SoftDelete(
		ctx, req.Msg.GetIds(), store.SoftDeleteOptions{RestrictToCreator: restrictToCreator},
	)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	topics, err := topicRecordsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.SoftDeleteTopicsResponse{Topics: topics}), nil
}

// SoftDeleteAllTopics soft-deletes every live topic created by the caller.
func (h *TopicHandler) SoftDeleteAllTopics(ctx context.Context, req *connect.Request[conversationv1.SoftDeleteAllTopicsRequest]) (*connect.Response[conversationv1.SoftDeleteAllTopicsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.topicStore(actor).SoftDeleteAll(ctx, store.SoftDeleteOptions{})
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	topics, err := topicRecordsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.SoftDeleteAllTopicsResponse{Topics: topics}), nil
}

// SoftDeleteTopicsBySessionId soft-deletes live topics attached to a session.
func (h *TopicHandler) SoftDeleteTopicsBySessionId(ctx context.Context, req *connect.Request[conversationv1.SoftDeleteTopicsBySessionIdRequest]) (*connect.Response[conversationv1.SoftDeleteTopicsBySessionIdResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	restrictToCreator, err := restrictToCreatorFromScope(req.Msg.GetScope())
	if err != nil {
		return nil, err
	}
	records, err := h.topicStore(actor).SoftDeleteBySessionID(
		ctx, optionalStringPtr(req.Msg.SessionId),
		store.SoftDeleteOptions{RestrictToCreator: restrictToCreator},
	)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	topics, err := topicRecordsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.SoftDeleteTopicsBySessionIdResponse{Topics: topics}), nil
}

// SoftDeleteTopicsByGroupId soft-deletes live topics attached to a group.
func (h *TopicHandler) SoftDeleteTopicsByGroupId(ctx context.Context, req *connect.Request[conversationv1.SoftDeleteTopicsByGroupIdRequest]) (*connect.Response[conversationv1.SoftDeleteTopicsByGroupIdResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	restrictToCreator, err := restrictToCreatorFromScope(req.Msg.GetScope())
	if err != nil {
		return nil, err
	}
	records, err := h.topicStore(actor).SoftDeleteByGroupID(
		ctx, optionalStringPtr(req.Msg.GroupId),
		store.SoftDeleteOptions{RestrictToCreator: restrictToCreator},
	)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	topics, err := topicRecordsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.SoftDeleteTopicsByGroupIdResponse{Topics: topics}), nil
}

// RestoreTopics restores trashed topics in caller scope.
func (h *TopicHandler) RestoreTopics(ctx context.Context, req *connect.Request[conversationv1.RestoreTopicsRequest]) (*connect.Response[conversationv1.RestoreTopicsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.topicStore(actor).Restore(ctx, req.Msg.GetIds())
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	topics, err := topicRecordsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.RestoreTopicsResponse{Topics: topics}), nil
}

// ListTrashedTopics returns trashed topics in caller scope by id.
func (h *TopicHandler) ListTrashedTopics(ctx context.Context, req *connect.Request[conversationv1.ListTrashedTopicsRequest]) (*connect.Response[conversationv1.ListTrashedTopicsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.topicStore(actor).FindTrashedByIDs(ctx, req.Msg.GetIds())
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	topics, err := topicRecordsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.ListTrashedTopicsResponse{Topics: topics}), nil
}

// PurgeTopics permanently deletes trashed topics in caller scope.
func (h *TopicHandler) PurgeTopics(ctx context.Context, req *connect.Request[conversationv1.PurgeTopicsRequest]) (*connect.Response[conversationv1.PurgeTopicsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	removed, err := h.topicStore(actor).Purge(ctx, req.Msg.GetIds())
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	return connect.NewResponse(&conversationv1.PurgeTopicsResponse{RemovedIds: removed}), nil
}
