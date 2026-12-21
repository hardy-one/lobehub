package app

import (
	"context"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

// FileShareUpdateInput carries the optional fields accepted by UpdateShare.
type FileShareUpdateInput struct {
	Visibility  *string
	Config      map[string]any
	ConfigSet   bool
	Metadata    map[string]any
	MetadataSet bool
}

// FileShareService validates file share lifecycle operations over the
// FileShareRepository port.
type FileShareService struct {
	repo FileShareRepository
}

// NewFileShareService builds a service over the injected repository.
func NewFileShareService(repo FileShareRepository) *FileShareService {
	return &FileShareService{repo: repo}
}

func (s *FileShareService) repository() (FileShareRepository, error) {
	if s == nil || s.repo == nil {
		return nil, store.ErrNilDB
	}
	return s.repo, nil
}

func normalizeFileShareResourceID(operation, fileID string) (string, error) {
	normalized := strings.TrimSpace(fileID)
	if normalized == "" || len(normalized) > 255 {
		return "", socialInvalid(operation, "file id is required")
	}
	return normalized, nil
}

// CreateShare creates or returns the existing share for a visible file.
func (s *FileShareService) CreateShare(
	ctx context.Context,
	fileID string,
	visibility *string,
	config map[string]any,
	metadata map[string]any,
) (*store.FileShareCreateResult, error) {
	const op = "create file share"
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	normalizedFileID, err := normalizeFileShareResourceID(op, fileID)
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
	return repo.CreateShare(ctx, normalizedFileID, resolvedVisibility, config, metadata)
}

// GetShare returns share settings for a file in caller scope.
func (s *FileShareService) GetShare(
	ctx context.Context,
	fileID string,
) (*store.FileShareRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	normalizedFileID, err := normalizeFileShareResourceID("get file share", fileID)
	if err != nil {
		return nil, err
	}
	return repo.GetByFileID(ctx, normalizedFileID)
}

// UpdateShare updates visibility, config and/or metadata.
func (s *FileShareService) UpdateShare(
	ctx context.Context,
	fileID string,
	input FileShareUpdateInput,
) (*store.FileShareRecord, error) {
	const op = "update file share"
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	normalizedFileID, err := normalizeFileShareResourceID(op, fileID)
	if err != nil {
		return nil, err
	}
	if input.Visibility == nil && !input.ConfigSet && !input.MetadataSet {
		return nil, socialInvalid(op, "at least one field is required")
	}
	patch := store.FileShareUpdate{}
	if input.Visibility != nil {
		if !core.IsValidShareVisibility(*input.Visibility) {
			return nil, socialInvalid(op, "visibility must be private or link")
		}
		value := *input.Visibility
		patch.Visibility = &value
	}
	if input.ConfigSet {
		patch.Config = store.SetOptional(input.Config)
	}
	if input.MetadataSet {
		patch.Metadata = store.SetOptional(input.Metadata)
	}
	return repo.UpdateShare(ctx, normalizedFileID, patch)
}

// DeleteShare removes the file share in caller scope.
func (s *FileShareService) DeleteShare(ctx context.Context, fileID string) (int64, error) {
	repo, err := s.repository()
	if err != nil {
		return 0, err
	}
	normalizedFileID, err := normalizeFileShareResourceID("delete file share", fileID)
	if err != nil {
		return 0, err
	}
	return repo.DeleteShare(ctx, normalizedFileID)
}

// GetSharedFile resolves public shared file data.
func (s *FileShareService) GetSharedFile(
	ctx context.Context,
	shareID string,
	accessUserID string,
) (*store.SharedFileRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	normalizedShareID := strings.TrimSpace(shareID)
	if normalizedShareID == "" {
		return nil, socialInvalid("get shared file", "share id is required")
	}
	return repo.GetSharedFile(ctx, normalizedShareID, accessUserID)
}
