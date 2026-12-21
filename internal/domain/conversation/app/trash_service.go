package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

const (
	maxTrashBatchSize = 200
	maxEmptyTrashSize = 1000
)

// Public failure codes surfaced through TrashFailure.
const (
	TrashFailureNotFound         = "notFound"
	TrashFailurePermissionDenied = "permissionDenied"
	TrashFailureParentTrashed    = "parentTrashed"
	TrashFailureBlocked          = "blocked"
	TrashFailureInvalidInput     = "invalidInput"
	TrashFailureInternal         = "internal"
)

// TrashServiceOption customizes the unified trash service.
type TrashServiceOption func(*TrashService)

// WithTrashPort registers a cross-domain trash adapter. Conversation resource
// kinds are always handled directly by the repository; ports extend the
// service with agent/knowledge and other trash-aware roots.
func WithTrashPort(port conversation.TrashDomainPort) TrashServiceOption {
	return func(s *TrashService) {
		if port != nil {
			s.ports = append(s.ports, port)
		}
	}
}

// TrashService orchestrates the unified recycle bin over the injected
// TrashRepository and optional cross-domain ports. Validation lives here using
// the pure core rules; the store repeats boundary validation so direct use
// stays safe.
type TrashService struct {
	repo  TrashRepository
	ports []conversation.TrashDomainPort
}

// NewTrashService builds a service over the injected repository port.
func NewTrashService(repo TrashRepository, opts ...TrashServiceOption) *TrashService {
	service := &TrashService{repo: repo}
	for _, opt := range opts {
		if opt != nil {
			opt(service)
		}
	}
	return service
}

func (s *TrashService) repository() (TrashRepository, error) {
	if s == nil || s.repo == nil {
		return nil, store.ErrNilDB
	}
	return s.repo, nil
}

func (s *TrashService) portFor(resourceType string) conversation.TrashDomainPort {
	if s == nil {
		return nil
	}
	for _, port := range s.ports {
		if port != nil && port.Supports(resourceType) {
			return port
		}
	}
	return nil
}

func (s *TrashService) isSupportedType(resourceType string) bool {
	if core.IsConversationTrashResourceType(resourceType) {
		return true
	}
	return s.portFor(resourceType) != nil
}

// SupportedTypes returns the resource kinds this service can list and manage.
func (s *TrashService) SupportedTypes() []string {
	all := core.UnifiedTrashResourceTypes()
	result := make([]string, 0, len(all))
	for _, resourceType := range all {
		if s.isSupportedType(resourceType) {
			result = append(result, resourceType)
		}
	}
	return result
}

func (s *TrashService) normalizeTrashTypes(resourceTypes []string) ([]string, error) {
	if len(resourceTypes) == 0 {
		return s.SupportedTypes(), nil
	}
	seen := make(map[string]struct{}, len(resourceTypes))
	normalized := make([]string, 0, len(resourceTypes))
	for _, raw := range resourceTypes {
		value, ok := core.NormalizeUnifiedTrashResourceType(raw)
		if !ok || !s.isSupportedType(value) {
			return nil, fmt.Errorf("%w: resource type is not a supported trash type", store.ErrInvalidInput)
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

func normalizeTrashVisibility(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "":
		return "", nil
	case core.TrashVisibilityPublic:
		return core.TrashVisibilityPublic, nil
	case core.TrashVisibilityPrivate:
		return core.TrashVisibilityPrivate, nil
	default:
		return "", fmt.Errorf("%w: visibility must be public, private or empty", store.ErrInvalidInput)
	}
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
	types, err := s.normalizeTrashTypes(params.ResourceTypes)
	if err != nil {
		return store.TrashListResult{}, err
	}
	params.ResourceTypes = types
	visibility, err := normalizeTrashVisibility(params.Visibility)
	if err != nil {
		return store.TrashListResult{}, err
	}
	params.Visibility = visibility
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
	visibility string,
) (map[string]int64, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	types, err := s.normalizeTrashTypes(resourceTypes)
	if err != nil {
		return nil, err
	}
	normalizedVisibility, err := normalizeTrashVisibility(visibility)
	if err != nil {
		return nil, err
	}
	return repo.CountByType(ctx, types, normalizedVisibility)
}

func trashRootRef(rec *store.TrashItemRecord) conversation.TrashRoot {
	return conversation.TrashRoot{
		ItemID:          rec.ID,
		ResourceType:    rec.ResourceType,
		ResourceID:      rec.ResourceID,
		UserID:          rec.UserID,
		WorkspaceID:     rec.WorkspaceID,
		DeletedByUserID: rec.DeletedByUserID,
		ProjectID:       rec.ProjectID,
		Meta:            rec.Meta,
	}
}

func trashChildRefs(records []*store.TrashItemRecord) []conversation.TrashChild {
	children := make([]conversation.TrashChild, 0, len(records))
	for _, rec := range records {
		if rec == nil {
			continue
		}
		children = append(children, conversation.TrashChild{
			ItemID:       rec.ID,
			ResourceType: rec.ResourceType,
			ResourceID:   rec.ResourceID,
			Meta:         rec.Meta,
		})
	}
	return children
}

func trashFailureForError(itemID string, err error) TrashFailure {
	code := TrashFailureInternal
	message := "trash operation failed"
	switch {
	case errors.Is(err, store.ErrTrashParentTrashed) || errors.Is(err, conversation.ErrTrashParentTrashed):
		code, message = TrashFailureParentTrashed, "parent resource is in the recycle bin"
	case errors.Is(err, store.ErrTrashItemNotFound) || errors.Is(err, conversation.ErrTrashNotFound):
		code, message = TrashFailureNotFound, "trash item not found"
	case errors.Is(err, store.ErrPermissionDenied):
		code, message = TrashFailurePermissionDenied, "permission denied"
	case errors.Is(err, store.ErrTrashPurgeBlocked) || errors.Is(err, conversation.ErrTrashPurgeBlocked):
		code, message = TrashFailureBlocked, "trash item cannot be purged yet"
	case errors.Is(err, store.ErrInvalidInput) || errors.Is(err, conversation.ErrTrashResourceInvalid):
		code, message = TrashFailureInvalidInput, "invalid trash input"
	}
	return TrashFailure{ItemID: itemID, Code: code, Message: message}
}

func isFatalTrashError(err error) bool {
	return errors.Is(err, context.Canceled) ||
		errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, store.ErrNilDB)
}

// loadManageableRoots resolves requested root ids in input order and reports
// missing (out-of-scope) and unmanageable roots separately.
func (s *TrashService) loadManageableRoots(
	ctx context.Context,
	repo TrashRepository,
	ids []string,
) ([]*store.TrashItemRecord, []TrashFailure, error) {
	found, err := repo.FindRootsInScope(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[string]*store.TrashItemRecord, len(found))
	foundIDs := make([]string, 0, len(found))
	for _, rec := range found {
		byID[rec.ID] = rec
		foundIDs = append(foundIDs, rec.ID)
	}
	manageable := map[string]bool{}
	if len(foundIDs) > 0 {
		manageable, err = repo.FindManageableRootIDs(ctx, foundIDs)
		if err != nil {
			return nil, nil, err
		}
	}
	roots := make([]*store.TrashItemRecord, 0, len(ids))
	failures := make([]TrashFailure, 0)
	for _, id := range ids {
		rec, ok := byID[id]
		if !ok {
			failures = append(failures, TrashFailure{
				ItemID: id, Code: TrashFailureNotFound, Message: "trash item not found",
			})
			continue
		}
		if !manageable[id] {
			failures = append(failures, TrashFailure{
				ItemID: id, Code: TrashFailurePermissionDenied,
				Message: "only the member who deleted this trash item or a workspace owner/admin (for public roots) can manage it",
			})
			continue
		}
		roots = append(roots, rec)
	}
	return roots, failures, nil
}

type restoreAttemptResult int

const (
	restoreDone restoreAttemptResult = iota
	restoreParentBlocked
	restoreFailed
)

func (s *TrashService) restoreOne(
	ctx context.Context,
	repo TrashRepository,
	root *store.TrashItemRecord,
) (restoreAttemptResult, TrashFailure, error) {
	if core.IsConversationTrashResourceType(root.ResourceType) {
		_, err := repo.Restore(ctx, []string{root.ID})
		if err == nil {
			return restoreDone, TrashFailure{}, nil
		}
		if isFatalTrashError(err) {
			return restoreFailed, TrashFailure{}, err
		}
		if errors.Is(err, store.ErrTrashParentTrashed) {
			return restoreParentBlocked, TrashFailure{}, nil
		}
		return restoreFailed, trashFailureForError(root.ID, err), nil
	}
	port := s.portFor(root.ResourceType)
	if port == nil {
		return restoreFailed, TrashFailure{
			ItemID: root.ID, Code: TrashFailureNotFound, Message: "resource type is not supported",
		}, nil
	}
	err := port.RestoreRoot(ctx, trashRootRef(root))
	if err != nil {
		if isFatalTrashError(err) {
			return restoreFailed, TrashFailure{}, err
		}
		if errors.Is(err, conversation.ErrTrashParentTrashed) {
			return restoreParentBlocked, TrashFailure{}, nil
		}
		return restoreFailed, trashFailureForError(root.ID, err), nil
	}
	if err := repo.RemoveRootByID(ctx, root.ID); err != nil {
		if isFatalTrashError(err) {
			return restoreFailed, TrashFailure{}, err
		}
		return restoreFailed, trashFailureForError(root.ID, err), nil
	}
	return restoreDone, TrashFailure{}, nil
}

// Restore restores recycle-bin roots. Conversation-only services keep the
// original all-or-nothing repository batch; a unified service (when ports are
// wired) restores roots with dependency retries and reports per-root failures.
func (s *TrashService) Restore(
	ctx context.Context,
	ids []string,
) (TrashRestoreOutcome, error) {
	repo, err := s.repository()
	if err != nil {
		return TrashRestoreOutcome{}, err
	}
	normalized, err := normalizeTrashBatchIDs(ids, "ids")
	if err != nil {
		return TrashRestoreOutcome{}, err
	}
	if len(s.ports) == 0 {
		items, err := repo.Restore(ctx, normalized)
		if err != nil {
			return TrashRestoreOutcome{}, err
		}
		return TrashRestoreOutcome{Items: items}, nil
	}
	roots, failures, err := s.loadManageableRoots(ctx, repo, normalized)
	if err != nil {
		return TrashRestoreOutcome{}, err
	}
	order := make(map[string]int, len(normalized))
	for index, id := range normalized {
		order[id] = index
	}
	restored := make([]*store.TrashItemRecord, 0, len(roots))
	pending := roots
	for len(pending) > 0 {
		next := make([]*store.TrashItemRecord, 0)
		progressed := false
		for _, root := range pending {
			outcome, failure, attemptErr := s.restoreOne(ctx, repo, root)
			if attemptErr != nil {
				return TrashRestoreOutcome{}, attemptErr
			}
			switch outcome {
			case restoreDone:
				restored = append(restored, root)
				progressed = true
			case restoreParentBlocked:
				next = append(next, root)
			default:
				failures = append(failures, failure)
			}
		}
		if !progressed {
			for _, root := range next {
				failures = append(failures, TrashFailure{
					ItemID: root.ID, Code: TrashFailureParentTrashed,
					Message: "parent resource is in the recycle bin",
				})
			}
			break
		}
		pending = next
	}
	sortTrashItemsByOrder(restored, order)
	sortTrashFailuresByOrder(failures, order)
	return TrashRestoreOutcome{Items: restored, Failures: failures}, nil
}

func (s *TrashService) purgeOne(
	ctx context.Context,
	repo TrashRepository,
	root *store.TrashItemRecord,
) (store.TrashPurgeResult, TrashFailure, error) {
	if core.IsConversationTrashResourceType(root.ResourceType) {
		result, err := repo.Purge(ctx, []string{root.ID})
		if err == nil {
			return result, TrashFailure{}, nil
		}
		if isFatalTrashError(err) {
			return store.TrashPurgeResult{}, TrashFailure{}, err
		}
		return store.TrashPurgeResult{}, trashFailureForError(root.ID, err), nil
	}
	port := s.portFor(root.ResourceType)
	if port == nil {
		return store.TrashPurgeResult{}, TrashFailure{
			ItemID: root.ID, Code: TrashFailureNotFound, Message: "resource type is not supported",
		}, nil
	}
	children, err := repo.FindChildrenByRootID(ctx, root.ID)
	if err != nil {
		if isFatalTrashError(err) {
			return store.TrashPurgeResult{}, TrashFailure{}, err
		}
		return store.TrashPurgeResult{}, trashFailureForError(root.ID, err), nil
	}
	if err := port.PurgeRoot(ctx, trashRootRef(root), trashChildRefs(children)); err != nil {
		if isFatalTrashError(err) {
			return store.TrashPurgeResult{}, TrashFailure{}, err
		}
		return store.TrashPurgeResult{}, trashFailureForError(root.ID, err), nil
	}
	if err := repo.RemoveRootByID(ctx, root.ID); err != nil {
		if isFatalTrashError(err) {
			return store.TrashPurgeResult{}, TrashFailure{}, err
		}
		return store.TrashPurgeResult{}, trashFailureForError(root.ID, err), nil
	}
	return store.TrashPurgeResult{
		RemovedItemIDs:     []string{root.ID},
		RemovedResourceIDs: []string{root.ResourceID},
	}, TrashFailure{}, nil
}

// Purge permanently removes recycle-bin roots. Conversation-only services
// keep the original atomic repository batch; unified services purge per root
// and report failures while keeping failed roots listed.
func (s *TrashService) Purge(
	ctx context.Context,
	ids []string,
) (TrashPurgeOutcome, error) {
	repo, err := s.repository()
	if err != nil {
		return TrashPurgeOutcome{}, err
	}
	normalized, err := normalizeTrashBatchIDs(ids, "ids")
	if err != nil {
		return TrashPurgeOutcome{}, err
	}
	if len(s.ports) == 0 {
		result, err := repo.Purge(ctx, normalized)
		if err != nil {
			return TrashPurgeOutcome{}, err
		}
		return TrashPurgeOutcome{Result: result}, nil
	}
	roots, failures, err := s.loadManageableRoots(ctx, repo, normalized)
	if err != nil {
		return TrashPurgeOutcome{}, err
	}
	order := make(map[string]int, len(normalized))
	for index, id := range normalized {
		order[id] = index
	}
	result := store.TrashPurgeResult{
		RemovedItemIDs:     make([]string, 0, len(roots)),
		RemovedResourceIDs: make([]string, 0, len(roots)),
	}
	for _, root := range roots {
		removed, failure, attemptErr := s.purgeOne(ctx, repo, root)
		if attemptErr != nil {
			return TrashPurgeOutcome{}, attemptErr
		}
		if failure.ItemID != "" {
			failures = append(failures, failure)
			continue
		}
		result.RemovedItemIDs = append(result.RemovedItemIDs, removed.RemovedItemIDs...)
		result.RemovedResourceIDs = append(result.RemovedResourceIDs, removed.RemovedResourceIDs...)
	}
	sortTrashFailuresByOrder(failures, order)
	return TrashPurgeOutcome{Result: result, Failures: failures}, nil
}

// Empty permanently deletes up to limit matching recycle-bin roots.
func (s *TrashService) Empty(
	ctx context.Context,
	params store.EmptyTrashParams,
) (TrashEmptyOutcome, error) {
	repo, err := s.repository()
	if err != nil {
		return TrashEmptyOutcome{}, err
	}
	types, err := s.normalizeTrashTypes(params.ResourceTypes)
	if err != nil {
		return TrashEmptyOutcome{}, err
	}
	visibility, err := normalizeTrashVisibility(params.Visibility)
	if err != nil {
		return TrashEmptyOutcome{}, err
	}
	params.ResourceTypes = types
	params.Visibility = visibility
	limit := params.Limit
	if limit == 0 {
		limit = store.DefaultEmptyTrashLimit
	}
	if limit < 0 || limit > maxEmptyTrashSize {
		return TrashEmptyOutcome{}, fmt.Errorf("%w: limit must be between 1 and %d", store.ErrInvalidInput, maxEmptyTrashSize)
	}
	params.Limit = limit
	if err := repo.CheckEmptyAccess(ctx, visibility); err != nil {
		return TrashEmptyOutcome{}, err
	}
	if len(s.ports) == 0 {
		result, err := repo.Empty(ctx, params)
		if err != nil {
			return TrashEmptyOutcome{}, err
		}
		return TrashEmptyOutcome{
			RemovedItemIDs: result.RemovedItemIDs,
			PurgedCount:    result.PurgedCount,
			HasMore:        result.HasMore,
		}, nil
	}
	candidates, err := repo.ListRootCandidates(
		ctx, types, visibility, params.ExpiredOnly, limit,
	)
	if err != nil {
		return TrashEmptyOutcome{}, err
	}
	hasMoreRows := len(candidates) > limit
	if hasMoreRows {
		candidates = candidates[:limit]
	}
	outcome := TrashEmptyOutcome{
		RemovedItemIDs: make([]string, 0, len(candidates)),
	}
	for _, root := range candidates {
		removed, failure, attemptErr := s.purgeOne(ctx, repo, root)
		if attemptErr != nil {
			return TrashEmptyOutcome{}, attemptErr
		}
		if failure.ItemID != "" {
			outcome.Failures = append(outcome.Failures, failure)
			continue
		}
		outcome.RemovedItemIDs = append(outcome.RemovedItemIDs, removed.RemovedItemIDs...)
	}
	outcome.PurgedCount = int64(len(outcome.RemovedItemIDs))
	outcome.HasMore = hasMoreRows && outcome.PurgedCount > 0
	return outcome, nil
}

// TrashResources moves resources into the recycle bin per owning domain and
// returns the registered roots in request order.
func (s *TrashService) TrashResources(
	ctx context.Context,
	resources []store.TrashResourceSpec,
) (TrashResourcesOutcome, error) {
	repo, err := s.repository()
	if err != nil {
		return TrashResourcesOutcome{}, err
	}
	if len(resources) == 0 {
		return TrashResourcesOutcome{}, fmt.Errorf("%w: resources must contain at least one resource", store.ErrInvalidInput)
	}
	if len(resources) > maxTrashBatchSize {
		return TrashResourcesOutcome{}, fmt.Errorf("%w: resources must contain at most %d resources", store.ErrInvalidInput, maxTrashBatchSize)
	}
	normalized := make([]store.TrashResourceSpec, 0, len(resources))
	seen := make(map[string]struct{}, len(resources))
	for _, raw := range resources {
		resourceType, ok := core.NormalizeUnifiedTrashResourceType(raw.ResourceType)
		if !ok || !s.isSupportedType(resourceType) {
			return TrashResourcesOutcome{}, fmt.Errorf("%w: resource type is not a supported trash type", store.ErrInvalidInput)
		}
		resourceID := strings.TrimSpace(raw.ResourceID)
		if resourceID == "" {
			return TrashResourcesOutcome{}, fmt.Errorf("%w: resource id is required", store.ErrInvalidInput)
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
	if len(s.ports) == 0 {
		items, err := repo.TrashResources(ctx, normalized)
		if err != nil {
			return TrashResourcesOutcome{}, err
		}
		return TrashResourcesOutcome{Items: items}, nil
	}
	conversationSpecs := make([]store.TrashResourceSpec, 0)
	externalByPort := make(map[conversation.TrashDomainPort][]conversation.TrashResourceRef)
	portOrder := make([]conversation.TrashDomainPort, 0)
	for _, spec := range normalized {
		if core.IsConversationTrashResourceType(spec.ResourceType) {
			conversationSpecs = append(conversationSpecs, spec)
			continue
		}
		port := s.portFor(spec.ResourceType)
		if port == nil {
			return TrashResourcesOutcome{}, fmt.Errorf("%w: resource type is not supported", store.ErrInvalidInput)
		}
		if _, ok := externalByPort[port]; !ok {
			portOrder = append(portOrder, port)
		}
		externalByPort[port] = append(externalByPort[port], conversation.TrashResourceRef{
			ResourceType: spec.ResourceType,
			ResourceID:   spec.ResourceID,
		})
	}
	if len(conversationSpecs) > 0 {
		if _, err := repo.TrashResources(ctx, conversationSpecs); err != nil {
			return TrashResourcesOutcome{}, err
		}
	}
	for _, port := range portOrder {
		if err := port.TrashResources(ctx, externalByPort[port]); err != nil {
			return TrashResourcesOutcome{}, mapPortTrashError(err)
		}
	}
	outcome := TrashResourcesOutcome{Items: make([]*store.TrashItemRecord, 0, len(normalized))}
	for _, spec := range normalized {
		root, err := repo.FindRootByResource(ctx, spec.ResourceType, spec.ResourceID)
		if err != nil {
			if isFatalTrashError(err) {
				return TrashResourcesOutcome{}, err
			}
			outcome.Failures = append(outcome.Failures, trashFailureForError("", err))
			continue
		}
		if root == nil {
			outcome.Failures = append(outcome.Failures, TrashFailure{
				Code: TrashFailureNotFound, Message: "trash item not found after registration",
			})
			continue
		}
		outcome.Items = append(outcome.Items, root)
	}
	return outcome, nil
}

func mapPortTrashError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, conversation.ErrTrashParentTrashed):
		return store.ErrTrashParentTrashed
	case errors.Is(err, conversation.ErrTrashNotFound):
		return store.ErrTrashItemNotFound
	case errors.Is(err, conversation.ErrTrashPurgeBlocked):
		return store.ErrTrashPurgeBlocked
	case errors.Is(err, conversation.ErrTrashResourceInvalid):
		return store.ErrInvalidInput
	default:
		return err
	}
}

func sortTrashItemsByOrder(items []*store.TrashItemRecord, order map[string]int) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && order[items[j].ID] < order[items[j-1].ID]; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

func sortTrashFailuresByOrder(failures []TrashFailure, order map[string]int) {
	for i := 1; i < len(failures); i++ {
		for j := i; j > 0; j-- {
			left, leftOK := order[failures[j-1].ItemID]
			right, rightOK := order[failures[j].ItemID]
			if !leftOK {
				left = len(order) + j
			}
			if !rightOK {
				right = len(order) + j
			}
			if right >= left {
				break
			}
			failures[j], failures[j-1] = failures[j-1], failures[j]
		}
	}
}
