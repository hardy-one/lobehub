package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// DocumentService implements agent document application rules over the
// PostgreSQL store.
type DocumentService struct {
	db      *sql.DB
	members *store.MembershipStore
	now     func() time.Time
}

// NewDocumentService creates the agent document application service.
func NewDocumentService(db *sql.DB, opts ...ResourceServiceOption) *DocumentService {
	cfg := newResourceServiceConfig(opts)
	return &DocumentService{
		db:      db,
		members: store.NewMembershipStore(db),
		now:     cfg.clock,
	}
}

func (s *DocumentService) documentStore(actor Actor) *store.AgentDocumentStore {
	return store.NewAgentDocumentStore(s.db, store.AgentDocumentStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

func (s *DocumentService) agentStore(actor Actor) *store.AgentStore {
	return store.NewAgentStore(s.db, store.AgentStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

func validateDocumentCreateInput(input store.CreateAgentDocumentInput) error {
	if strings.TrimSpace(input.AgentID) == "" {
		return badRequest("agent id is required")
	}
	if input.DocumentID != nil && strings.TrimSpace(*input.DocumentID) == "" {
		return badRequest("document id must not be blank")
	}
	if input.AccessSelf != nil {
		if err := core.ValidateDocumentAccess(int32(*input.AccessSelf)); err != nil {
			return validationError(err)
		}
	}
	if input.AccessShared != nil {
		if err := core.ValidateDocumentAccess(int32(*input.AccessShared)); err != nil {
			return validationError(err)
		}
	}
	if input.AccessPublic != nil {
		if err := core.ValidateDocumentAccess(int32(*input.AccessPublic)); err != nil {
			return validationError(err)
		}
	}
	if input.PolicyLoad != nil {
		if err := core.ValidatePolicyLoad(strings.TrimSpace(*input.PolicyLoad)); err != nil {
			return validationError(err)
		}
	}
	if input.TemplateID != nil {
		if err := core.ValidateDocumentTemplateID(*input.TemplateID); err != nil {
			return validationError(err)
		}
	}
	if input.DocumentID == nil {
		if err := core.ValidateDocumentFilename(input.Filename); err != nil {
			return validationError(err)
		}
		if input.FileType != nil && strings.TrimSpace(*input.FileType) == "" {
			return badRequest("file type must not be blank")
		}
		if input.SourceType != nil && strings.TrimSpace(*input.SourceType) == "" {
			return badRequest("source type must not be blank")
		}
		if input.ParentID != nil && len(*input.ParentID) > 255 {
			return badRequest("parent id must be at most 255 characters")
		}
	}
	return nil
}

// CreateDocument creates a backing document and binding or idempotently
// associates an existing scoped document.
func (s *DocumentService) CreateDocument(
	ctx context.Context,
	actor Actor,
	input store.CreateAgentDocumentInput,
) (*store.AgentDocumentRecord, bool, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, false, err
	}
	input.AgentID = strings.TrimSpace(input.AgentID)
	if input.PolicyLoad != nil {
		trimmed := strings.TrimSpace(*input.PolicyLoad)
		input.PolicyLoad = &trimmed
	}
	if err := validateDocumentCreateInput(input); err != nil {
		return nil, false, err
	}
	if _, err := s.agentStore(normalized).GetByID(ctx, input.AgentID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, false, notFound("agent not found")
		}
		return nil, false, mapStoreError("get agent", err)
	}
	normalizePolicy := input.DocumentID == nil || input.Policy != nil ||
		input.PolicyLoadPos != nil || input.PolicyLoadFormat != nil || input.PolicyLoadRule != nil
	if normalizePolicy {
		policy, position, format, rule, normErr := core.NormalizeAgentDocumentPolicy(
			input.Policy,
			trimmedValue(input.PolicyLoadPos),
			trimmedValue(input.PolicyLoadFormat),
			trimmedValue(input.PolicyLoadRule),
		)
		if normErr != nil {
			return nil, false, validationError(normErr)
		}
		input.Policy = policy
		input.PolicyLoadPos = stringPointer(position)
		input.PolicyLoadFormat = stringPointer(format)
		input.PolicyLoadRule = stringPointer(rule)
	}
	rec, created, err := s.documentStore(normalized).Create(ctx, input)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			if input.DocumentID != nil {
				return nil, false, notFound("document not found")
			}
			return nil, false, notFound("agent not found")
		}
		return nil, false, mapStoreError("create agent document", err)
	}
	return rec, created, nil
}

// GetDocument returns one live visible binding.
func (s *DocumentService) GetDocument(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.AgentDocumentRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("id is required")
	}
	rec, err := s.documentStore(normalized).GetByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("agent document not found")
	}
	if err != nil {
		return nil, mapStoreError("get agent document", err)
	}
	return rec, nil
}

func validateDocumentListParams(
	params store.ListAgentDocumentsParams,
) (store.ListAgentDocumentsParams, error) {
	limit, offset, err := normalizeResourceListLimit(params.Limit, params.Offset)
	if err != nil {
		return params, err
	}
	params.Limit = limit
	params.Offset = offset
	if params.PolicyLoad != nil {
		value := strings.TrimSpace(*params.PolicyLoad)
		if value != "" {
			if err := core.ValidatePolicyLoad(value); err != nil {
				return params, validationError(err)
			}
		}
		params.PolicyLoad = &value
	}
	if params.SourceType != nil {
		value := strings.ToLower(strings.TrimSpace(*params.SourceType))
		switch value {
		case "", "all", "file", "web":
		default:
			return params, badRequest("source type must be all, file or web")
		}
		params.SourceType = &value
	}
	return params, nil
}

// ListDocuments returns one page of visible bindings and the total count.
func (s *DocumentService) ListDocuments(
	ctx context.Context,
	actor Actor,
	params store.ListAgentDocumentsParams,
) ([]*store.AgentDocumentRecord, int, error) {
	params, err := validateDocumentListParams(params)
	if err != nil {
		return nil, 0, err
	}
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, 0, err
	}
	items, total, err := s.documentStore(normalized).List(ctx, params)
	if err != nil {
		return nil, 0, mapStoreError("list agent documents", err)
	}
	return items, total, nil
}

func validateDocumentUpdate(update store.AgentDocumentUpdate) error {
	if update.Empty() {
		return badRequest("at least one updatable field is required")
	}
	if update.TemplateID.Set && update.TemplateID.Value != nil {
		if err := core.ValidateDocumentTemplateID(*update.TemplateID.Value); err != nil {
			return validationError(err)
		}
	}
	if update.AccessSelf.Set {
		if err := core.ValidateDocumentAccess(int32(update.AccessSelf.Value)); err != nil {
			return validationError(err)
		}
	}
	if update.AccessShared.Set {
		if err := core.ValidateDocumentAccess(int32(update.AccessShared.Value)); err != nil {
			return validationError(err)
		}
	}
	if update.AccessPublic.Set {
		if err := core.ValidateDocumentAccess(int32(update.AccessPublic.Value)); err != nil {
			return validationError(err)
		}
	}
	if update.PolicyLoad.Set {
		if err := core.ValidatePolicyLoad(strings.TrimSpace(update.PolicyLoad.Value)); err != nil {
			return validationError(err)
		}
	}
	if update.PolicyLoadPos.Set {
		if err := core.ValidateDocumentLoadPosition(strings.TrimSpace(update.PolicyLoadPos.Value)); err != nil {
			return validationError(err)
		}
	}
	if update.PolicyLoadFormat.Set {
		if err := core.ValidateDocumentLoadFormat(strings.TrimSpace(update.PolicyLoadFormat.Value)); err != nil {
			return validationError(err)
		}
	}
	if update.PolicyLoadRule.Set {
		if err := core.ValidateDocumentLoadRule(strings.TrimSpace(update.PolicyLoadRule.Value)); err != nil {
			return validationError(err)
		}
	}
	if update.Policy.Set && update.Policy.Value != nil {
		if _, ok := update.Policy.Value.(map[string]any); !ok {
			return badRequest("policy must be a JSON object")
		}
	}
	if update.Filename.Set {
		if update.Filename.Value == nil {
			return badRequest("filename must not be cleared")
		}
		if err := core.ValidateDocumentFilename(*update.Filename.Value); err != nil {
			return validationError(err)
		}
	}
	if update.FileType.Set {
		if update.FileType.Value == nil || strings.TrimSpace(*update.FileType.Value) == "" {
			return badRequest("file type must not be cleared")
		}
	}
	if update.ParentID.Set && update.ParentID.Value != nil && len(*update.ParentID.Value) > 255 {
		return badRequest("parent id must be at most 255 characters")
	}
	return nil
}

// UpdateDocument patches binding settings and backing document metadata.
func (s *DocumentService) UpdateDocument(
	ctx context.Context,
	actor Actor,
	id string,
	update store.AgentDocumentUpdate,
) (*store.AgentDocumentRecord, error) {
	writeNormalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("id is required")
	}
	if err := validateDocumentUpdate(update); err != nil {
		return nil, err
	}
	if update.PolicyLoad.Set {
		trimmed := strings.TrimSpace(update.PolicyLoad.Value)
		update.PolicyLoad = store.SetOptional(trimmed)
	}
	if update.PolicyLoadPos.Set {
		trimmed := strings.TrimSpace(update.PolicyLoadPos.Value)
		update.PolicyLoadPos = store.SetOptional(trimmed)
	}
	if update.PolicyLoadFormat.Set {
		trimmed := strings.TrimSpace(update.PolicyLoadFormat.Value)
		update.PolicyLoadFormat = store.SetOptional(trimmed)
	}
	if update.PolicyLoadRule.Set {
		trimmed := strings.TrimSpace(update.PolicyLoadRule.Value)
		update.PolicyLoadRule = store.SetOptional(trimmed)
	}
	rec, err := s.documentStore(writeNormalized).Update(ctx, id, update)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("agent document not found")
	}
	if err != nil {
		return nil, mapStoreError("update agent document", err)
	}
	return rec, nil
}

// DeleteDocument soft-deletes one visible live binding.
func (s *DocumentService) DeleteDocument(
	ctx context.Context,
	actor Actor,
	id string,
	deleteReason *string,
) (*store.AgentDocumentRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("id is required")
	}
	rec, err := s.documentStore(normalized).SoftDelete(ctx, id, deleteReason)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("agent document not found")
	}
	if err != nil {
		return nil, mapStoreError("delete agent document", err)
	}
	return rec, nil
}

// RestoreDocument restores one soft-deleted binding in scope.
func (s *DocumentService) RestoreDocument(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.AgentDocumentRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("id is required")
	}
	rec, err := s.documentStore(normalized).Restore(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("agent document not found")
	}
	if err != nil {
		return nil, mapStoreError("restore agent document", err)
	}
	return rec, nil
}
