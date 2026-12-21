package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// TopicAnalysisRepository is the persistence port consumed by
// TopicAnalysisService. store.TopicAnalysisStore implements it; tests may
// substitute fakes.
type TopicAnalysisRepository interface {
	Save(ctx context.Context, params store.SaveTopicAnalysisParams) (*store.TopicAnalysisRecord, error)
	SnapshotTopicUsage(ctx context.Context, topicID string) (*store.TopicUsageSnapshot, error)
	FindByTopic(ctx context.Context, topicID, taxonomyVersion string) (*store.TopicAnalysisRecord, error)
	FindByTopicVersion(ctx context.Context, topicID, taxonomyVersion string) (*store.TopicAnalysisRecord, error)
	SetReview(
		ctx context.Context,
		topicID, taxonomyVersion string,
		source store.TopicAnalysisReviewSource,
		review map[string]any,
	) (*store.TopicAnalysisRecord, error)
	ListReviewed(
		ctx context.Context,
		params store.ListReviewedTopicAnalysesParams,
	) (store.ListReviewedTopicAnalysesResult, error)
}
