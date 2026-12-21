package api

import (
	"context"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func heatmapPointsToProto(points []store.HeatmapPoint) []*conversationv1.HeatmapPoint {
	mapped := make([]*conversationv1.HeatmapPoint, len(points))
	for index, point := range points {
		mapped[index] = &conversationv1.HeatmapPoint{Date: point.Date, Count: point.Count, Level: point.Level}
	}
	return mapped
}

func (h *MessageHandler) GetHeatmaps(ctx context.Context, req *connect.Request[conversationv1.GetHeatmapsRequest]) (*connect.Response[conversationv1.GetHeatmapsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	points, err := h.messageService(actor).GetHeatmaps(ctx)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.GetHeatmapsResponse{Items: heatmapPointsToProto(points)}), nil
}

func (h *MessageHandler) GetTokenHeatmaps(ctx context.Context, req *connect.Request[conversationv1.GetTokenHeatmapsRequest]) (*connect.Response[conversationv1.GetTokenHeatmapsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	points, err := h.messageService(actor).GetTokenHeatmaps(ctx)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.GetTokenHeatmapsResponse{Items: heatmapPointsToProto(points)}), nil
}
