package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

// DocumentLikeService orchestrates document like operations over the
// DocumentLikeRepository port.
type DocumentLikeService struct {
	repo DocumentLikeRepository
}

// NewDocumentLikeService builds a service over the injected repository.
func NewDocumentLikeService(repo DocumentLikeRepository) *DocumentLikeService {
	return &DocumentLikeService{repo: repo}
}

func (s *DocumentLikeService) repository() (DocumentLikeRepository, error) {
	if s == nil || s.repo == nil {
		return nil, store.ErrNilDB
	}
	return s.repo, nil
}

func normalizeDocumentLikeID(documentID string) (string, error) {
	normalized, ok := core.NormalizeDocumentCommentID(documentID)
	if !ok {
		return "", socialInvalid("document like", "document id is required")
	}
	return normalized, nil
}

// Like likes a visible document idempotently.
func (s *DocumentLikeService) Like(
	ctx context.Context,
	documentID string,
) (*store.DocumentLikeResult, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	normalized, err := normalizeDocumentLikeID(documentID)
	if err != nil {
		return nil, err
	}
	return repo.Like(ctx, normalized)
}

// Unlike withdraws the caller's like idempotently.
func (s *DocumentLikeService) Unlike(
	ctx context.Context,
	documentID string,
) (*store.DocumentUnlikeResult, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	normalized, err := normalizeDocumentLikeID(documentID)
	if err != nil {
		return nil, err
	}
	return repo.Unlike(ctx, normalized)
}

// Summary returns the aggregate like state for a visible document.
func (s *DocumentLikeService) Summary(
	ctx context.Context,
	documentID string,
) (*store.DocumentLikeSummary, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	normalized, err := normalizeDocumentLikeID(documentID)
	if err != nil {
		return nil, err
	}
	return repo.Summary(ctx, normalized)
}
