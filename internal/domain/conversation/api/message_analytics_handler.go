package api

import (
	"context"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// ListAll returns visible messages with analytics filters and pagination.
func (h *MessageHandler) ListAll(ctx context.Context, req *connect.Request[conversationv1.ListAllRequest]) (*connect.Response[conversationv1.ListAllResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	params := store.MessageAnalyticsListParams{
		Filters: messageAnalyticsFiltersFromProto(req.Msg.Filters),
	}
	if req.Msg.Current != nil {
		if *req.Msg.Current < 0 {
			return nil, invalidArgument("current must be non-negative")
		}
		params.Current = int(*req.Msg.Current)
	}
	if req.Msg.PageSize != nil {
		if *req.Msg.PageSize < 1 || *req.Msg.PageSize > 1000 {
			return nil, invalidArgument("page_size must be between 1 and 1000")
		}
		params.PageSize = int(*req.Msg.PageSize)
	}
	svc := h.messageService(actor)
	result, err := svc.ListAll(ctx, params)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	items, err := messageRecordsWithRelationsToProto(ctx, svc, result.Items)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.ListAllResponse{Items: items, Total: result.Total}), nil
}

func (h *MessageHandler) Count(ctx context.Context, req *connect.Request[conversationv1.CountRequest]) (*connect.Response[conversationv1.CountResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	count, err := h.messageService(actor).Count(ctx, messageAnalyticsFiltersFromProto(req.Msg.Filters))
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.CountResponse{Count: count}), nil
}
