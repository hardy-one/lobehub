package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// TopicShareRepository is the persistence port consumed by TopicShareService.
// The PostgreSQL implementation is store.TopicShareStore; tests may substitute
// fakes.
type TopicShareRepository interface {
	Enable(ctx context.Context, topicID string, visibility *string) (*store.TopicShareRecord, error)
	GetByTopicID(ctx context.Context, topicID string) (*store.TopicShareRecord, error)
	UpdateVisibility(ctx context.Context, topicID string, visibility *string) (*store.TopicShareRecord, error)
	DeleteByTopicID(ctx context.Context, topicID string) (int64, error)
	FindByShareID(ctx context.Context, shareID string) (*store.TopicShareAccessRecord, error)
	IncrementPageView(ctx context.Context, shareID string) (*store.TopicShareRecord, error)
}
