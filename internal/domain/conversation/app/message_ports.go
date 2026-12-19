package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// MessageRepository is the persistence port consumed by MessageService. The
// PostgreSQL implementation is store.MessageStore; tests may substitute fakes.
type MessageRepository interface {
	Create(ctx context.Context, input store.CreateMessageInput) (*store.MessageRecord, error)
	BatchCreate(ctx context.Context, inputs []store.CreateMessageInput) ([]*store.MessageRecord, error)
	FindByID(ctx context.Context, id string) (*store.MessageRecord, error)
	FindByIDs(ctx context.Context, ids []string) ([]*store.MessageRecord, error)
	FindByClientID(ctx context.Context, clientID string) (*store.MessageRecord, error)
	Query(ctx context.Context, params store.QueryMessagesParams) (store.QueryMessagesResult, error)
	QueryBySessionID(ctx context.Context, sessionID *string) ([]*store.MessageRecord, error)
	QueryTopicMessageTree(ctx context.Context, topicID string, threadID *string) ([]store.MessageTreeNode, error)
	Children(ctx context.Context, parentID string) ([]*store.MessageRecord, error)
	IsDescendantOf(ctx context.Context, topicID, ancestorID, descendantID string) (bool, error)
	Update(ctx context.Context, id string, patch store.MessageUpdate) (*store.MessageRecord, error)
	UpdateMetadata(ctx context.Context, id string, patch map[string]any) (*store.MessageRecord, error)
	Delete(ctx context.Context, id string) (int64, error)
	DeleteMany(ctx context.Context, ids []string) (int64, error)
	DeleteAll(ctx context.Context) (int64, error)
	SoftDelete(ctx context.Context, ids []string, opts store.MessageSoftDeleteOptions) ([]*store.SoftDeletedMessage, error)
	Restore(ctx context.Context, entries []store.RestoreMessageEntry) ([]*store.MessageRecord, error)
	FindTrashedByIDs(ctx context.Context, ids []string) ([]*store.MessageRecord, error)
	Purge(ctx context.Context, ids []string) ([]string, error)
}
