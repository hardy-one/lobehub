package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// TopicDocumentRepository is the persistence port consumed by
// TopicDocumentService. The PostgreSQL implementation is
// store.TopicDocumentStore; tests may substitute fakes.
type TopicDocumentRepository interface {
	Associate(ctx context.Context, documentID, topicID string) (*store.TopicDocumentAssociationRecord, error)
	Create(ctx context.Context, input store.CreateTopicDocumentInput) (*store.CreateTopicDocumentResult, error)
	Disassociate(ctx context.Context, documentID, topicID string) (int64, error)
	GetAssociation(ctx context.Context, documentID, topicID string) (*store.TopicDocumentAssociationRecord, error)
	FindByTopicID(ctx context.Context, topicID string, filterType *string) ([]*store.TopicDocumentRecord, error)
	ListByTopic(ctx context.Context, params store.ListTopicDocumentsParams) (*store.TopicDocumentPage, error)
	FindVerbatimTwin(ctx context.Context, params store.FindTopicDocumentTwinParams) (*store.TopicDocumentRecord, error)
	FindTopicIDsByDocumentID(ctx context.Context, documentID string) ([]string, error)
	DeleteByTopicID(ctx context.Context, topicID string) (int64, error)
	DeleteByDocumentID(ctx context.Context, documentID string) (int64, error)
}
