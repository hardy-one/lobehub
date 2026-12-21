package api

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
	conversationwiring "github.com/hardy-one/lobehub-native/internal/domain/conversation/wiring"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const (
	maxRankTopicLimit   = 50
	maxRecentTopicLimit = 50
)

func (h *TopicHandler) readService(actor *kernel.ActorContext) *app.TopicReadService {
	workspaceID := ""
	if value := workspaceIDOption(actor); value != nil {
		workspaceID = *value
	}
	return app.NewTopicReadService(h.topicStore(actor), app.TopicReadOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
		AccessGuard: conversationwiring.NewTopicAccessGuard(h.db, conversationwiring.TopicAccessGuardOptions{
			UserID:      actor.UserID(),
			WorkspaceID: workspaceID,
		}),
	})
}

// QueryTopics lists the caller's management feed with optional last-assistant
// message previews (baseline topic.queryTopics).
func (h *TopicHandler) QueryTopics(
	ctx context.Context,
	req *connect.Request[conversationv1.QueryTopicsRequest],
) (*connect.Response[conversationv1.QueryTopicsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	params := store.QueryTopicFeedParams{
		WithLastMessage: msg.GetWithLastMessage(),
	}
	if msg.PageSize != nil {
		if *msg.PageSize < 0 {
			return nil, invalidArgument("pageSize must be non-negative")
		}
		if *msg.PageSize > store.MaxTopicFeedPageSize {
			return nil, invalidArgument("pageSize must be at most 500")
		}
		params.PageSizeSet = true
		params.PageSize = int(*msg.PageSize)
	}
	statuses, err := topicStatusesFromProto(msg.GetStatuses())
	if err != nil {
		return nil, err
	}
	params.Statuses = statuses

	items, err := h.topicStore(actor).QueryTopicFeed(ctx, params)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	mapped, err := queryTopicFeedItemsToProto(items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.QueryTopicsResponse{Items: mapped}), nil
}

// CountTopics counts visible live non-channel topics with optional filters.
func (h *TopicHandler) CountTopics(
	ctx context.Context,
	req *connect.Request[conversationv1.CountTopicsRequest],
) (*connect.Response[conversationv1.CountTopicsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	rangeValues := msg.GetRange()
	if len(rangeValues) != 0 && len(rangeValues) != 2 {
		return nil, invalidArgument("range must contain exactly two values")
	}
	params := store.CountTopicsParams{
		AgentID:     optionalStringPtr(msg.AgentId),
		ContainerID: optionalStringPtr(msg.ContainerId),
		StartDate:   optionalStringPtr(msg.StartDate),
		EndDate:     optionalStringPtr(msg.EndDate),
	}
	if len(rangeValues) == 2 {
		params.Range = []string{rangeValues[0], rangeValues[1]}
	}
	count, err := h.topicStore(actor).Count(ctx, params)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	return connect.NewResponse(&conversationv1.CountTopicsResponse{Count: count}), nil
}

// HasTopics reports whether the caller has no visible live topics (baseline
// topic.hasTopics returns count === 0).
func (h *TopicHandler) HasTopics(
	ctx context.Context,
	req *connect.Request[conversationv1.HasTopicsRequest],
) (*connect.Response[conversationv1.HasTopicsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	count, err := h.topicStore(actor).Count(ctx, store.CountTopicsParams{})
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	return connect.NewResponse(&conversationv1.HasTopicsResponse{
		NoTopics: count == 0,
		Count:    count,
	}), nil
}

// HasTopicFiles reports whether any visible topic among ids has files.
func (h *TopicHandler) HasTopicFiles(
	ctx context.Context,
	req *connect.Request[conversationv1.HasTopicFilesRequest],
) (*connect.Response[conversationv1.HasTopicFilesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if len(req.Msg.GetIds()) == 0 {
		return nil, invalidArgument("ids must contain at least one topic id")
	}
	hasFiles, err := h.topicStore(actor).HasTopicFiles(ctx, req.Msg.GetIds())
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	return connect.NewResponse(&conversationv1.HasTopicFilesResponse{HasFiles: hasFiles}), nil
}

// GetMaxTaskDuration returns the longest completed operation duration.
func (h *TopicHandler) GetMaxTaskDuration(
	ctx context.Context,
	req *connect.Request[conversationv1.GetMaxTaskDurationRequest],
) (*connect.Response[conversationv1.GetMaxTaskDurationResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	seconds, err := h.topicStore(actor).MaxTaskDuration(ctx)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	return connect.NewResponse(&conversationv1.GetMaxTaskDurationResponse{Seconds: seconds}), nil
}

// RankTopics ranks visible topics by message count.
func (h *TopicHandler) RankTopics(
	ctx context.Context,
	req *connect.Request[conversationv1.RankTopicsRequest],
) (*connect.Response[conversationv1.RankTopicsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	limit := 10
	if req.Msg.Limit != nil {
		if *req.Msg.Limit < 1 || *req.Msg.Limit > maxRankTopicLimit {
			return nil, invalidArgument("limit must be between 1 and 50")
		}
		limit = int(*req.Msg.Limit)
	}
	items, err := h.topicStore(actor).Rank(ctx, limit)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	return connect.NewResponse(&conversationv1.RankTopicsResponse{
		Items: topicRankItemsToProto(items),
	}), nil
}

// RecentTopics returns recent topics with agent or group summaries.
func (h *TopicHandler) RecentTopics(
	ctx context.Context,
	req *connect.Request[conversationv1.RecentTopicsRequest],
) (*connect.Response[conversationv1.RecentTopicsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	limit := 12
	if req.Msg.Limit != nil {
		if *req.Msg.Limit < 1 || *req.Msg.Limit > maxRecentTopicLimit {
			return nil, invalidArgument("limit must be between 1 and 50")
		}
		limit = int(*req.Msg.Limit)
	}
	items, err := h.topicStore(actor).Recent(ctx, limit)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	mapped, err := recentTopicsToProto(items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.RecentTopicsResponse{Items: mapped}), nil
}

// SearchTopics searches visible topics by title and message content.
func (h *TopicHandler) SearchTopics(
	ctx context.Context,
	req *connect.Request[conversationv1.SearchTopicsRequest],
) (*connect.Response[conversationv1.SearchTopicsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	s := h.topicStore(actor)

	resolved, err := s.ResolveConversationContext(
		ctx, optionalStringPtr(msg.AgentId), optionalStringPtr(msg.SessionId),
	)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	groupID := optionalStringPtr(msg.GroupId)
	onlyMine := msg.GetOnlyMine()
	primaryScope := store.TopicKeywordScope{
		AgentID:      resolved.AgentID,
		GroupID:      groupID,
		ContainerID:  resolved.SessionID,
		ContainerSet: true,
		OnlyMine:     onlyMine,
	}
	search := func(scope store.TopicKeywordScope) ([]*store.TopicRecord, error) {
		items, searchErr := s.QueryByKeyword(ctx, msg.GetKeywords(), scope)
		if searchErr != nil && store.IsPgSearchUnavailable(searchErr) {
			return s.QueryByKeywordLike(ctx, msg.GetKeywords(), scope)
		}
		return items, searchErr
	}
	primary, err := search(primaryScope)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	topics := primary
	if resolved.AgentID != nil && resolved.SessionID != nil && !pointerNonEmpty(groupID) {
		legacy, legacyErr := search(store.TopicKeywordScope{
			ContainerID:  resolved.SessionID,
			ContainerSet: true,
			OnlyMine:     onlyMine,
		})
		if legacyErr != nil {
			return nil, mapTopicStoreError(legacyErr)
		}
		seen := make(map[string]struct{}, len(primary))
		for _, topic := range primary {
			seen[topic.ID] = struct{}{}
		}
		for _, topic := range legacy {
			if topic.AgentID != nil {
				continue
			}
			if _, ok := seen[topic.ID]; ok {
				continue
			}
			seen[topic.ID] = struct{}{}
			topics = append(topics, topic)
		}
	}
	mapped, err := topicRecordsToProto(topics)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.SearchTopicsResponse{Items: mapped}), nil
}

// GetTopicTranscript returns one viewable topic and a page of its transcript.
func (h *TopicHandler) GetTopicTranscript(
	ctx context.Context,
	req *connect.Request[conversationv1.GetTopicTranscriptRequest],
) (*connect.Response[conversationv1.GetTopicTranscriptResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	input, err := app.ParseTopicTranscriptInput(
		req.Msg.IncludeMessages, req.Msg.Limit, req.Msg.Offset,
	)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	result, err := h.readService(actor).GetTopicTranscript(ctx, req.Msg.GetTopicId(), input)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	topic, err := topicRecordToProto(result.Topic)
	if err != nil {
		return nil, internalError()
	}
	items, err := transcriptMessagesToProto(result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetTopicTranscriptResponse{
		Topic: topic,
		Items: items,
		Total: result.Total,
	}), nil
}

// GetTopicContext returns the markdown topic context.
func (h *TopicHandler) GetTopicContext(
	ctx context.Context,
	req *connect.Request[conversationv1.GetTopicContextRequest],
) (*connect.Response[conversationv1.GetTopicContextResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	result, err := h.readService(actor).GetTopicContext(ctx, req.Msg.GetTopicId())
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	return connect.NewResponse(&conversationv1.GetTopicContextResponse{
		Content: result.Content,
		Success: result.Success,
	}), nil
}

// GetTopicTranscriptOperation reads a transcript under an operation token.
func (h *TopicHandler) GetTopicTranscriptOperation(
	ctx context.Context,
	req *connect.Request[conversationv1.GetTopicTranscriptOperationRequest],
) (*connect.Response[conversationv1.GetTopicTranscriptOperationResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if actor.PrincipalType() != kernel.PrincipalInternal || actor.HeteroOperationID() == "" {
		return nil, unauthenticatedError()
	}
	if !actor.HasHeteroCapability(kernel.CapHeteroIngest) {
		return nil, permissionDeniedError("operation token lacks hetero:ingest capability")
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	input, err := app.ParseTopicTranscriptInput(
		req.Msg.IncludeMessages, req.Msg.Limit, req.Msg.Offset,
	)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	result, err := h.readService(actor).GetTopicTranscriptOperation(
		ctx, actor.HeteroOperationID(), req.Msg.GetTopicId(), input,
	)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	topic, err := topicRecordToProto(result.Topic)
	if err != nil {
		return nil, internalError()
	}
	items, err := transcriptMessagesToProto(result.Items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetTopicTranscriptOperationResponse{
		Topic: topic,
		Items: items,
		Total: result.Total,
	}), nil
}

func pointerNonEmpty(value *string) bool {
	return value != nil && strings.TrimSpace(*value) != ""
}
