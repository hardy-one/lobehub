package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

const (
	maxTrashBatchSize = 200
	maxEmptyTrashSize = 1000
)

// TrashService orchestrates the conversation recycle bin over the injected
// TrashRepository port. Validation lives here using the pure core rules; the
// store repeats boundary validation so direct use stays safe.
type TrashService struct {
	repo TrashRepository
}

// NewTrashService builds a service over the injected repository port.
func NewTrashService(repo TrashRepository) *TrashService {
	return &TrashService{repo: repo}
}

func (s *TrashService) repository() (TrashRepository, error) {
	if s == nil || s.repo == nil {
		return nil, store.ErrNilDB
	}
	return s.repo, nil
}

func normalizeTrashTypes(resourceTypes []string) ([]string, error) {
	if len(resourceTypes) == 0 {
		return nil, nil
	}
	seen := make(map[string]struct{}, len(resourceTypes))
	normalized := make([]string, 0, len(resourceTypes))
	for _, raw := range resourceTypes {
		value, ok := core.NormalizeTrashResourceType(raw)
		if !ok {
			return nil, fmt.Errorf("%w: resource type is not a known conversation trash type", store.ErrInvalidInput)
		}
		if _, duplicate := seen[value]; duplicate {
			continue
		}
		seen[value] = struct{}{}
		normalized = append(normalized, value)
	}
	return normalized, nil
}

func normalizeTrashBatchIDs(ids []string, field string) ([]string, error) {
	if len(ids) == 0 {
		return nil, fmt.Errorf("%w: %s must contain at least one id", store.ErrInvalidInput, field)
	}
	seen := make(map[string]struct{}, len(ids))
	normalized := make([]string, 0, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			return nil, fmt.Errorf("%w: %s must not contain a blank id", store.ErrInvalidInput, field)
		}
		if _, duplicate := seen[id]; duplicate {
			continue
		}
		seen[id] = struct{}{}
		normalized = append(normalized, id)
	}
	if len(normalized) > maxTrashBatchSize {
		return nil, fmt.Errorf("%w: %s must contain at most %d ids", store.ErrInvalidInput, field, maxTrashBatchSize)
	}
	return normalized, nil
}

// List returns recycle-bin root items with keyset pagination.
func (s *TrashService) List(
	ctx context.Context,
	params store.TrashListParams,
) (store.TrashListResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.TrashListResult{}, err
	}
	types, err := normalizeTrashTypes(params.ResourceTypes)
	if err != nil {
		return store.TrashListResult{}, err
	}
	params.ResourceTypes = types
	if params.Limit < 0 || params.Limit > store.MaxTrashListLimit {
		return store.TrashListResult{}, fmt.Errorf("%w: limit must be between 1 and %d", store.ErrInvalidInput, store.MaxTrashListLimit)
	}
	if params.Cursor != nil && strings.TrimSpace(params.Cursor.ID) == "" {
		return store.TrashListResult{}, fmt.Errorf("%w: cursor id is required", store.ErrInvalidInput)
	}
	return repo.List(ctx, params)
}

// CountByType returns recycle-bin root counts per resource type.
func (s *TrashService) CountByType(
	ctx context.Context,
	resourceTypes []string,
) (map[string]int64, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	types, err := normalizeTrashTypes(resourceTypes)
	if err != nil {
		return nil, err
	}
	return repo.CountByType(ctx, types)
}

// Restore atomically restores recycle-bin roots.
func (s *TrashService) Restore(
	ctx context.Context,
	ids []string,
) ([]*store.TrashItemRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	normalized, err := normalizeTrashBatchIDs(ids, "ids")
	if err != nil {
		return nil, err
	}
	return repo.Restore(ctx, normalized)
}

// Purge atomically permanently deletes recycle-bin roots and their cascades.
func (s *TrashService) Purge(
	ctx context.Context,
	ids []string,
) (store.TrashPurgeResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.TrashPurgeResult{}, err
	}
	normalized, err := normalizeTrashBatchIDs(ids, "ids")
	if err != nil {
		return store.TrashPurgeResult{}, err
	}
	return repo.Purge(ctx, normalized)
}

// Empty permanently deletes up to limit matching recycle-bin roots.
func (s *TrashService) Empty(
	ctx context.Context,
	params store.EmptyTrashParams,
) (store.EmptyTrashResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.EmptyTrashResult{}, err
	}
	types, err := normalizeTrashTypes(params.ResourceTypes)
	if err != nil {
		return store.EmptyTrashResult{}, err
	}
	params.ResourceTypes = types
	if params.Limit < 0 || params.Limit > maxEmptyTrashSize {
		return store.EmptyTrashResult{}, fmt.Errorf("%w: limit must be between 1 and %d", store.ErrInvalidInput, maxEmptyTrashSize)
	}
	return repo.Empty(ctx, params)
}

// TrashResources atomically moves conversation resources into the recycle bin.
func (s *TrashService) TrashResources(
	ctx context.Context,
	resources []store.TrashResourceSpec,
) ([]*store.TrashItemRecord, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	if len(resources) == 0 {
		return nil, fmt.Errorf("%w: resources must contain at least one resource", store.ErrInvalidInput)
	}
	if len(resources) > maxTrashBatchSize {
		return nil, fmt.Errorf("%w: resources must contain at most %d resources", store.ErrInvalidInput, maxTrashBatchSize)
	}
	normalized := make([]store.TrashResourceSpec, 0, len(resources))
	seen := make(map[string]struct{}, len(resources))
	for _, raw := range resources {
		resourceType, ok := core.NormalizeTrashResourceType(raw.ResourceType)
		if !ok {
			return nil, fmt.Errorf("%w: resource type is not a known conversation trash type", store.ErrInvalidInput)
		}
		resourceID := strings.TrimSpace(raw.ResourceID)
		if resourceID == "" {
			return nil, fmt.Errorf("%w: resource id is required", store.ErrInvalidInput)
		}
		key := resourceType + "\x00" + resourceID
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		normalized = append(normalized, store.TrashResourceSpec{
			ResourceType: resourceType,
			ResourceID:   resourceID,
		})
	}
	return repo.TrashResources(ctx, normalized)
}
