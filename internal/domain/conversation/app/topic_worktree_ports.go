package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// TopicWorktreeRepository is the persistence port consumed by
// TopicWorktreeService. store.TopicStore implements it; tests may substitute
// fakes.
type TopicWorktreeRepository interface {
	FindOwnedWorktreeTopics(ctx context.Context, ids []string) ([]store.OwnedWorktreeTopicRow, error)
	FindPendingOwnedWorktreeTopics(ctx context.Context, deviceID *string) ([]store.OwnedWorktreeTopicRow, error)
	FindOwnersOfWorktree(ctx context.Context, path string) ([]store.OwnedWorktreeTopicRow, error)
	CountLiveTopicsUsingWorktree(ctx context.Context, excludeIDs []string, path string) (int, error)
	UpdateOwnedWorktree(
		ctx context.Context,
		topicID, path string,
		apply func(core.OwnedWorktree, store.OwnedWorktreeTopicRow) *core.OwnedWorktree,
	) (*core.OwnedWorktree, error)
	UpdateMetadata(ctx context.Context, id string, patch map[string]any) (*store.TopicRecord, error)
}
