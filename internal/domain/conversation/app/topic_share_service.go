package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// ErrTopicShareForbidden marks a share that exists but whose visibility denies
// the caller access (a private share requested by anyone other than its owner).
var ErrTopicShareForbidden = errors.New("conversation/app: topic share access forbidden")

// TopicShareService orchestrates topic share management and public-link access
// metadata over the TopicShareRepository port.
type TopicShareService struct {
	repo TopicShareRepository
}

// NewTopicShareService builds a service over the injected repository port.
func NewTopicShareService(repo TopicShareRepository) *TopicShareService {
	return &TopicShareService{repo: repo}
}

func (s *TopicShareService) repository() (TopicShareRepository, error) {
	if s == nil || s.repo == nil {
		return nil, store.ErrNilDB
	}
	return s.repo, nil
}

// Enable creates or returns the share for a topic, defaulting visibility to
// private when the caller passes nil.
func (s *TopicShareService) Enable(
	ctx context.Context,
	topicID string,
	visibility *string,
) (*store.TopicShareRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(topicID) == "" {
		return nil, fmt.Errorf("%w: topic id is required", store.ErrInvalidInput)
	}
	resolved, ok := core.ResolveTopicShareVisibility(visibility)
	if !ok {
		return nil, fmt.Errorf("%w: topic share visibility must be private or link", store.ErrInvalidInput)
	}
	return repo.Enable(ctx, topicID, &resolved)
}

func (s *TopicShareService) GetByTopicID(
	ctx context.Context,
	topicID string,
) (*store.TopicShareRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.GetByTopicID(ctx, topicID)
}

// UpdateVisibility requires an explicit private/link value.
func (s *TopicShareService) UpdateVisibility(
	ctx context.Context,
	topicID string,
	visibility *string,
) (*store.TopicShareRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(topicID) == "" {
		return nil, fmt.Errorf("%w: topic id is required", store.ErrInvalidInput)
	}
	if visibility == nil || !core.IsValidTopicShareVisibility(*visibility) {
		return nil, fmt.Errorf("%w: topic share visibility must be private or link", store.ErrInvalidInput)
	}
	return repo.UpdateVisibility(ctx, topicID, visibility)
}

func (s *TopicShareService) DeleteByTopicID(ctx context.Context, topicID string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	return repo.DeleteByTopicID(ctx, topicID)
}

// ResolveAccess looks up a share id and applies the baseline visibility rule:
// missing or trashed topics return (nil, nil); a private share requested by a
// non-owner returns ErrTopicShareForbidden; link shares and the owner succeed.
func (s *TopicShareService) ResolveAccess(
	ctx context.Context,
	shareID string,
	callerUserID string,
) (*store.TopicShareAccessRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	rec, err := repo.FindByShareID(ctx, shareID)
	if err != nil || rec == nil {
		return rec, err
	}
	if !core.CanAccessTopicShare(rec.Visibility, rec.OwnerID, callerUserID) {
		return nil, ErrTopicShareForbidden
	}
	return rec, nil
}

// RecordView verifies access and then increments the share page view count.
func (s *TopicShareService) RecordView(
	ctx context.Context,
	shareID string,
	callerUserID string,
) (*store.TopicShareRecord, error) {
	rec, err := s.ResolveAccess(ctx, shareID, callerUserID)
	if err != nil || rec == nil {
		return nil, err
	}
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	return repo.IncrementPageView(ctx, shareID)
}
