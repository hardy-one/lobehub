package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

// DocumentShareService validates document share lifecycle operations over the
// DocumentShareRepository port.
type DocumentShareService struct {
	repo DocumentShareRepository
}

// NewDocumentShareService builds a service over the injected repository.
func NewDocumentShareService(repo DocumentShareRepository) *DocumentShareService {
	return &DocumentShareService{repo: repo}
}

func (s *DocumentShareService) repository() (DocumentShareRepository, error) {
	if s == nil || s.repo == nil {
		return nil, store.ErrNilDB
	}
	return s.repo, nil
}

func normalizeDocumentShareID(documentID string) (string, error) {
	normalized, ok := core.NormalizeDocumentCommentID(documentID)
	if !ok {
		return "", socialInvalid("document share", "document id is required")
	}
	return normalized, nil
}

// CreateShare creates or returns the existing share for a visible document.
func (s *DocumentShareService) CreateShare(
	ctx context.Context,
	documentID string,
	visibility *string,
	permission *string,
) (*store.DocumentShareCreateResult, error) {
	const op = "create document share"
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	normalizedDocumentID, err := normalizeDocumentShareID(documentID)
	if err != nil {
		return nil, err
	}
	resolvedVisibility := core.ShareVisibilityPrivate
	if visibility != nil {
		resolvedVisibility = *visibility
		if !core.IsValidShareVisibility(resolvedVisibility) {
			return nil, socialInvalid(op, "visibility must be private or link")
		}
	}
	resolvedPermission := core.DocumentSharePermissionRead
	if permission != nil {
		resolvedPermission = *permission
		if !core.IsValidDocumentSharePermission(resolvedPermission) {
			return nil, socialInvalid(op, "permission must be read, comment or edit")
		}
	}
	return repo.CreateShare(ctx, normalizedDocumentID, resolvedVisibility, resolvedPermission)
}

// GetShare returns share settings for a visible document.
func (s *DocumentShareService) GetShare(
	ctx context.Context,
	documentID string,
) (*store.DocumentShareRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	normalizedDocumentID, err := normalizeDocumentShareID(documentID)
	if err != nil {
		return nil, err
	}
	return repo.GetByDocumentID(ctx, normalizedDocumentID)
}

// UpdateShare updates visibility and/or permission.
func (s *DocumentShareService) UpdateShare(
	ctx context.Context,
	documentID string,
	visibility *string,
	permission *string,
) (*store.DocumentShareRecord, error) {
	const op = "update document share"
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	normalizedDocumentID, err := normalizeDocumentShareID(documentID)
	if err != nil {
		return nil, err
	}
	if visibility == nil && permission == nil {
		return nil, socialInvalid(op, "at least one field is required")
	}
	patch := store.DocumentShareUpdate{}
	if visibility != nil {
		if !core.IsValidShareVisibility(*visibility) {
			return nil, socialInvalid(op, "visibility must be private or link")
		}
		value := *visibility
		patch.Visibility = &value
	}
	if permission != nil {
		if !core.IsValidDocumentSharePermission(*permission) {
			return nil, socialInvalid(op, "permission must be read, comment or edit")
		}
		value := *permission
		patch.Permission = &value
	}
	return repo.UpdateShare(ctx, normalizedDocumentID, patch)
}

// DeleteShare removes the document share in caller scope.
func (s *DocumentShareService) DeleteShare(ctx context.Context, documentID string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	normalizedDocumentID, err := normalizeDocumentShareID(documentID)
	if err != nil {
		return 0, err
	}
	return repo.DeleteShare(ctx, normalizedDocumentID)
}

// GetSharedDocument resolves public shared document data.
func (s *DocumentShareService) GetSharedDocument(
	ctx context.Context,
	documentID string,
	accessUserID string,
) (*store.DocumentShareAccessRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	normalizedDocumentID, err := normalizeDocumentShareID(documentID)
	if err != nil {
		return nil, err
	}
	return repo.GetSharedDocument(ctx, normalizedDocumentID, accessUserID)
}
