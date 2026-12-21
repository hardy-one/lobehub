package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// TopicCommentRepository is the persistence port consumed by
// TopicCommentService. The PostgreSQL implementation is
// store.TopicCommentStore; tests may substitute fakes.
type TopicCommentRepository interface {
	Create(ctx context.Context, input store.CreateTopicCommentInput) (store.CreateTopicCommentResult, error)
	FindByID(ctx context.Context, id string, opts store.TopicCommentReadOptions) (*store.TopicCommentRecord, error)
	Update(ctx context.Context, id string, patch store.UpdateTopicCommentInput) (*store.UpdateTopicCommentResult, error)
	Delete(ctx context.Context, id string) (string, error)
	ModerateRemove(ctx context.Context, id string) (*store.TopicCommentRecord, error)
	RestoreModeratedWithOverride(ctx context.Context, id string, allowAnyModerator bool) (*store.TopicCommentRecord, error)
	ListThreads(ctx context.Context, params store.ListTopicCommentThreadsParams, opts store.TopicCommentReadOptions) (store.TopicCommentThreadPage, error)
	ListReplies(ctx context.Context, params store.ListTopicCommentRepliesParams, opts store.TopicCommentReadOptions) (store.TopicCommentReplyPage, error)
	Summary(ctx context.Context, topicID string) (store.TopicCommentSummary, error)
}

// TopicCommentPermissions is the workspace RBAC capability summary consumed by
// moderation paths.
type TopicCommentPermissions struct {
	ModerateDelete bool
	RestoreAny     bool
}

// TopicCommentPermissionGuard resolves the caller's topic-comment RBAC
// capabilities. Implementations must fail closed (false, nil) for callers
// without an active workspace membership.
type TopicCommentPermissionGuard interface {
	TopicCommentPermissions(ctx context.Context) (TopicCommentPermissions, error)
}
