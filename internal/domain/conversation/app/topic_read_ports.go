package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// TopicReadRepository is the persistence port consumed by TopicReadService.
// store.TopicStore implements the methods; tests may substitute fakes.
// TopicAccessGuard enforces workspace resource permissions and restricted
// knowledge base content guards for topic reads. Implementations live in
// internal/domain/conversation/wiring and reuse the identity permission
// evaluator plus the knowledge wiring access resolver.
type TopicAccessGuard interface {
	CanViewTopic(ctx context.Context, topic *store.TopicRecord) (bool, error)
	AssertContentsAllowed(ctx context.Context, ids []string) error
}

// TopicContentIDReader is an optional repository capability: it resolves the
// document/file ids referenced by a topic so the restricted knowledge base
// guard can check them. Stores that do not implement it simply skip that check.
type TopicContentIDReader interface {
	QueryTopicContentIDs(ctx context.Context, topicID string) ([]string, error)
}

type TopicReadRepository interface {
	FindViewableTopic(ctx context.Context, id string) (*store.TopicRecord, error)
	QueryTopicTranscript(ctx context.Context, topicID string, limit, offset int) (store.TranscriptResult, error)
	QueryTopicMessagesForContext(ctx context.Context, topicID string) ([]*store.MessageRecord, error)
	FindAgentOperation(ctx context.Context, operationID string) (*store.AgentOperationRecord, error)
	IsNamedInConversation(ctx context.Context, conversationTopicID, topicID string) (bool, error)
}
