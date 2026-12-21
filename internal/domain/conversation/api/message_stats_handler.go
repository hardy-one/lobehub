package api

import (
	"context"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func (h *MessageHandler) TopicStats(ctx context.Context, req *connect.Request[conversationv1.TopicStatsRequest]) (*connect.Response[conversationv1.TopicStatsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	stats, err := h.messageService(actor).TopicStats(ctx, messageAnalyticsFiltersFromProto(req.Msg.Filters))
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	histogram := make([]*conversationv1.TopicStatsHistogramBucket, len(stats.Histogram))
	for index, bucket := range stats.Histogram {
		histogram[index] = &conversationv1.TopicStatsHistogramBucket{
			UserCount:  bucket.UserCount,
			TopicCount: bucket.TopicCount,
		}
	}
	return connect.NewResponse(&conversationv1.TopicStatsResponse{
		Topics:        stats.Topics,
		TotalMessages: stats.TotalMessages,
		Mean:          stats.Mean,
		Median:        stats.Median,
		P90:           stats.P90,
		P99:           stats.P99,
		Min:           stats.Min,
		Max:           stats.Max,
		Oneshot:       stats.Oneshot,
		OneshotRatio:  stats.OneshotRatio,
		Histogram:     histogram,
	}), nil
}
