package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// TopicReadRepository is the persistence port consumed by TopicReadService.
// store.TopicStore implements the methods; tests may substitute fakes.
type TopicReadRepository interface {
	FindViewableTopic(ctx context.Context, id string) (*store.TopicRecord, error)
	QueryTopicTranscript(ctx context.Context, topicID string, limit, offset int) (store.TranscriptResult, error)
	QueryTopicMessagesForContext(ctx context.Context, topicID string) ([]*store.MessageRecord, error)
	FindAgentOperation(ctx context.Context, operationID string) (*store.AgentOperationRecord, error)
	IsNamedInConversation(ctx context.Context, conversationTopicID, topicID string) (bool, error)
}
