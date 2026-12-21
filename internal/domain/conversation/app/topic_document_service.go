package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// TopicDocumentService validates ids/type filters and orchestrates the
// TopicDocumentRepository port (association management + topic document list).
type TopicDocumentService struct {
	repo TopicDocumentRepository
}

// NewTopicDocumentService builds a service over the injected repository port.
func NewTopicDocumentService(repo TopicDocumentRepository) *TopicDocumentService {
	return &TopicDocumentService{repo: repo}
}

func (s *TopicDocumentService) repository() (TopicDocumentRepository, error) {
	if s == nil || s.repo == nil {
		return nil, store.ErrNilDB
	}
	return s.repo, nil
}

func requireTopicDocumentIDs(documentID, topicID string) (string, string, error) {
	documentID = strings.TrimSpace(documentID)
	topicID = strings.TrimSpace(topicID)
	if documentID == "" || topicID == "" {
		return "", "", fmt.Errorf("%w: document id and topic id are required", store.ErrInvalidInput)
	}
	return documentID, topicID, nil
}

// Associate attaches a document to a topic idempotently.
func (s *TopicDocumentService) Associate(
	ctx context.Context,
	documentID string,
	topicID string,
) (*store.TopicDocumentAssociationRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	documentID, topicID, err = requireTopicDocumentIDs(documentID, topicID)
	if err != nil {
		return nil, err
	}
	return repo.Associate(ctx, documentID, topicID)
}

// Create validates the baseline notebook createDocument input and inserts the
// document, reusing an existing verbatim twin when present.
func (s *TopicDocumentService) Create(
	ctx context.Context,
	input store.CreateTopicDocumentInput,
) (*store.CreateTopicDocumentResult, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	input.TopicID = strings.TrimSpace(input.TopicID)
	if input.TopicID == "" {
		return nil, fmt.Errorf("%w: topic id is required", store.ErrInvalidInput)
	}
	input.FileType = strings.TrimSpace(input.FileType)
	if input.FileType == "" {
		input.FileType = "markdown"
	}
	input.Source = strings.TrimSpace(input.Source)
	if input.Source == "" {
		input.Source = "notebook"
	}
	input.SourceType = strings.TrimSpace(input.SourceType)
	if input.SourceType == "" {
		input.SourceType = "api"
	}
	if input.Description != nil {
		trimmed := strings.TrimSpace(*input.Description)
		input.Description = &trimmed
	}
	return repo.Create(ctx, input)
}

// FindVerbatimTwin returns the topic's existing verbatim document twin.
func (s *TopicDocumentService) FindVerbatimTwin(
	ctx context.Context,
	params store.FindTopicDocumentTwinParams,
) (*store.TopicDocumentRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	params.TopicID = strings.TrimSpace(params.TopicID)
	params.FileType = strings.TrimSpace(params.FileType)
	if params.TopicID == "" {
		return nil, fmt.Errorf("%w: topic id is required", store.ErrInvalidInput)
	}
	if params.FileType == "" {
		return nil, fmt.Errorf("%w: file type is required", store.ErrInvalidInput)
	}
	return repo.FindVerbatimTwin(ctx, params)
}

// Disassociate removes one document-topic association and returns the affected
// row count.
func (s *TopicDocumentService) Disassociate(
	ctx context.Context,
	documentID string,
	topicID string,
) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	documentID, topicID, err = requireTopicDocumentIDs(documentID, topicID)
	if err != nil {
		return 0, err
	}
	return repo.Disassociate(ctx, documentID, topicID)
}

// GetAssociation returns one visible association.
func (s *TopicDocumentService) GetAssociation(
	ctx context.Context,
	documentID string,
	topicID string,
) (*store.TopicDocumentAssociationRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	documentID, topicID, err = requireTopicDocumentIDs(documentID, topicID)
	if err != nil {
		return nil, err
	}
	return repo.GetAssociation(ctx, documentID, topicID)
}

// ListByTopic validates the optional file-type filter and lists topic
// documents.
func (s *TopicDocumentService) ListByTopic(
	ctx context.Context,
	topicID string,
	filterType *string,
) ([]*store.TopicDocumentRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	topicID = strings.TrimSpace(topicID)
	if topicID == "" {
		return nil, fmt.Errorf("%w: topic id is required", store.ErrInvalidInput)
	}
	if filterType != nil {
		trimmed := strings.TrimSpace(*filterType)
		if trimmed == "" {
			return nil, fmt.Errorf("%w: type filter must be non-empty", store.ErrInvalidInput)
		}
		filterType = &trimmed
	}
	return repo.FindByTopicID(ctx, topicID, filterType)
}

// ListByTopicPage validates the optional file-type filter and pagination
// bounds, then returns one stable page of topic documents.
func (s *TopicDocumentService) ListByTopicPage(
	ctx context.Context,
	params store.ListTopicDocumentsParams,
) (*store.TopicDocumentPage, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	params.TopicID = strings.TrimSpace(params.TopicID)
	if params.TopicID == "" {
		return nil, fmt.Errorf("%w: topic id is required", store.ErrInvalidInput)
	}
	if params.FilterType != nil {
		trimmed := strings.TrimSpace(*params.FilterType)
		if trimmed == "" {
			return nil, fmt.Errorf("%w: type filter must be non-empty", store.ErrInvalidInput)
		}
		params.FilterType = &trimmed
	}
	if params.Limit < 0 || params.Limit > store.MaxTopicDocumentListLimit {
		return nil, fmt.Errorf("%w: limit must be between 1 and %d", store.ErrInvalidInput, store.MaxTopicDocumentListLimit)
	}
	return repo.ListByTopic(ctx, params)
}

// ListTopicsForDocument lists visible topic ids associated with a document.
func (s *TopicDocumentService) ListTopicsForDocument(
	ctx context.Context,
	documentID string,
) ([]string, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	documentID = strings.TrimSpace(documentID)
	if documentID == "" {
		return nil, fmt.Errorf("%w: document id is required", store.ErrInvalidInput)
	}
	return repo.FindTopicIDsByDocumentID(ctx, documentID)
}

// DeleteByTopicID removes all associations of a topic.
func (s *TopicDocumentService) DeleteByTopicID(ctx context.Context, topicID string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.DeleteByTopicID(ctx, strings.TrimSpace(topicID))
}

// DeleteByDocumentID removes all associations of a document.
func (s *TopicDocumentService) DeleteByDocumentID(ctx context.Context, documentID string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.DeleteByDocumentID(ctx, strings.TrimSpace(documentID))
}
