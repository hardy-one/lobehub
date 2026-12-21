package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// TransferActor is the verified caller derived from kernel.ActorContext.
type TransferActor struct {
	UserID        string
	WorkspaceID   string
	PrincipalType kernel.AuthPrincipalType
}

// TransferRequestServiceOption configures a TransferRequestService.
type TransferRequestServiceOption func(*TransferRequestService)

// WithTransferRequestClock overrides the service clock (TTL and lazy expiry).
func WithTransferRequestClock(now func() time.Time) TransferRequestServiceOption {
	return func(s *TransferRequestService) {
		if now != nil {
			s.now = now
		}
	}
}

// TransferRequestService owns transfer request validation, workspace/resource
// authorization, state transitions and persistence error mapping.
type TransferRequestService struct {
	db  *sql.DB
	now func() time.Time
}

// NewTransferRequestService creates the service over db.
func NewTransferRequestService(db *sql.DB, opts ...TransferRequestServiceOption) *TransferRequestService {
	s := &TransferRequestService{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *TransferRequestService) storeFor(workspaceID string) *store.TransferRequestStore {
	now := time.Now
	if s != nil && s.now != nil {
		now = s.now
	}
	return store.NewTransferRequestStore(s.db, store.TransferStoreOptions{
		WorkspaceID: workspaceID,
		Clock:       now,
	})
}

func (s *TransferRequestService) authorizeActor(ctx context.Context, actor TransferActor) (TransferActor, error) {
	userID, workspaceID, err := normalizeDataActor(actor.UserID, actor.WorkspaceID, actor.PrincipalType)
	if err != nil {
		return TransferActor{}, err
	}
	if workspaceID == "" {
		return TransferActor{}, badRequest("Resource transfer requests only apply inside a workspace")
	}
	normalized := TransferActor{
		UserID:        userID,
		WorkspaceID:   workspaceID,
		PrincipalType: actor.PrincipalType,
	}
	if err := requireActiveWorkspaceMembership(ctx, s.db, userID, workspaceID); err != nil {
		return TransferActor{}, err
	}
	return normalized, nil
}

func isMemberTransferSupported(resourceType string) bool {
	return resourceType == string(identity.ResourceAgent) ||
		resourceType == string(identity.ResourceAgentGroup)
}

func mapTransferStoreError(operation string, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, store.ErrTransferRequestNotFound):
		return notFoundMessage("Transfer request not found")
	case errors.Is(err, store.ErrTransferRequestAlreadyPending):
		return alreadyExists("A transfer request is already pending for this resource")
	case errors.Is(err, store.ErrTransferRequestExpired):
		return failedPrecondition("This transfer request expired")
	case errors.Is(err, store.ErrTransferRequestNotPending):
		return failedPrecondition("This transfer request was already resolved")
	case errors.Is(err, store.ErrTransferRecipientIneligible):
		return badRequest("The recipient is not an active member of this workspace")
	case errors.Is(err, store.ErrTransferRecipientViewer):
		return badRequest("The recipient cannot own resources in this workspace")
	case errors.Is(err, store.ErrTransferRequestStale):
		return failedPrecondition("The resource changed since this request was created")
	case errors.Is(err, store.ErrTransferInitiatorStale):
		return failedPrecondition("The initiator's authority changed since this request was created")
	case errors.Is(err, store.ErrTransferUnsupported):
		return badRequest("Member transfer is not supported for this resource yet")
	case errors.Is(err, store.ErrTransferAgentOwnedByGroup):
		return failedPrecondition("This agent belongs to a chat group and cannot be handed over on its own")
	case errors.Is(err, store.ErrTransferSharedBlocked):
		return failedPrecondition("This agent cannot be transferred while a share link exists, including paused links.")
	case errors.Is(err, store.ErrTransferInProgress):
		return failedPrecondition("A previous transfer of this agent is still migrating its history")
	case errors.Is(err, store.ErrTransferCopyInProgress):
		return failedPrecondition("A previous copy of this agent is still duplicating its history")
	case errors.Is(err, store.ErrTransferGroupHiddenMember):
		return badRequest("The group references a member agent the recipient cannot access")
	case errors.Is(err, store.ErrDataInvalidArgument):
		return badRequest(strings.TrimPrefix(err.Error(), store.ErrDataInvalidArgument.Error()+": "))
	}
	return mapIdentityDataStoreError(operation, err)
}

func (s *TransferRequestService) validateRecipient(ctx context.Context, workspaceID, recipientID string) error {
	if strings.TrimSpace(recipientID) == "" {
		return badRequest("recipientId is required")
	}
	role, found, err := store.ActiveWorkspaceRole(ctx, s.db, recipientID, workspaceID)
	if err != nil {
		return internalError("check transfer recipient membership", err)
	}
	if !found {
		return badRequest("The recipient is not an active member of this workspace")
	}
	if strings.ToLower(strings.TrimSpace(role)) == "viewer" {
		return badRequest("The recipient cannot own resources in this workspace")
	}
	return nil
}

func transferDeniedAsNotFound(reason identity.ReasonCode) bool {
	switch reason {
	case identity.ReasonDenyResourceDeleted,
		identity.ReasonDenyWorkspaceMismatch,
		identity.ReasonDenyVisibilityRestricted,
		identity.ReasonDenyCallerAgentPublicVisibility,
		identity.ReasonDenyPersonalScopeDenied,
		identity.ReasonDenyNotWorkspaceMember,
		identity.ReasonDenyWorkspaceMemberRemoved:
		return true
	default:
		return false
	}
}

func (s *TransferRequestService) authorizeTransferResource(
	ctx context.Context,
	actor TransferActor,
	resourceType, resourceID string,
) (identity.ResourceMeta, error) {
	req, err := store.LoadPermissionContext(ctx, s.db, store.LoadRequest{
		ActorUserID:  actor.UserID,
		WorkspaceID:  actor.WorkspaceID,
		ResourceType: identity.ResourceType(resourceType),
		ResourceID:   resourceID,
		Action:       identity.ActionTransfer,
	})
	if err != nil {
		if errors.Is(err, store.ErrResourceNotFound) {
			return identity.ResourceMeta{}, notFoundMessage("Resource not found")
		}
		return identity.ResourceMeta{}, internalError("load transfer resource", err)
	}
	decision := identity.EvaluatePermission(req)
	if !decision.Allowed {
		if transferDeniedAsNotFound(decision.Reason) {
			return identity.ResourceMeta{}, notFoundMessage("Resource not found")
		}
		return identity.ResourceMeta{}, forbidden("You do not have permission to transfer this resource")
	}
	if req.Resource.WorkspaceID != actor.WorkspaceID {
		return identity.ResourceMeta{}, notFoundMessage("Resource not found")
	}
	return req.Resource, nil
}

// CreateTransferRequestInput carries one create request. PreviousOwnerID is
// derived from the resource row and never taken from the caller.
type CreateTransferRequestInput struct {
	ResourceType string
	ResourceID   string
	RecipientID  string
	Options      map[string]any
}

// ListTransferRequestsInput carries list filters and pagination.
type ListTransferRequestsInput struct {
	Status       *string
	ResourceType *string
	Limit        *int
	Offset       *int
}

// CreateTransferRequest creates a pending member transfer request after
// verifying resource ownership/transfer authority and recipient membership.
func (s *TransferRequestService) CreateTransferRequest(ctx context.Context, actor TransferActor, input CreateTransferRequestInput) (*store.TransferRequestRecord, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return nil, err
	}
	if input.ResourceType == "" {
		return nil, badRequest("resourceType is required")
	}
	if !store.IsTransferResourceType(input.ResourceType) {
		return nil, badRequest("invalid resource type")
	}
	if !isMemberTransferSupported(input.ResourceType) {
		return nil, badRequest(fmt.Sprintf("Member transfer is not supported for %s yet", input.ResourceType))
	}
	if strings.TrimSpace(input.ResourceID) == "" {
		return nil, badRequest("resourceId is required")
	}
	if strings.TrimSpace(input.RecipientID) == "" {
		return nil, badRequest("recipientId is required")
	}

	meta, err := s.authorizeTransferResource(ctx, normalized, input.ResourceType, input.ResourceID)
	if err != nil {
		return nil, err
	}
	if input.RecipientID == normalized.UserID || input.RecipientID == meta.OwnerID {
		return nil, badRequest("The resource already belongs to this member")
	}
	if err := s.validateRecipient(ctx, normalized.WorkspaceID, input.RecipientID); err != nil {
		return nil, err
	}

	record, err := s.storeFor(normalized.WorkspaceID).Create(ctx, store.CreateTransferRequestParams{
		ResourceType:    input.ResourceType,
		ResourceID:      input.ResourceID,
		InitiatorID:     normalized.UserID,
		RecipientID:     input.RecipientID,
		PreviousOwnerID: meta.OwnerID,
		Options:         input.Options,
	})
	if err != nil {
		return nil, mapTransferStoreError("create transfer request", err)
	}
	return record, nil
}

// GetTransferRequest returns one request visible to the caller.
func (s *TransferRequestService) GetTransferRequest(ctx context.Context, actor TransferActor, id string) (*store.TransferRequestRecord, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return nil, err
	}
	if id == "" {
		return nil, badRequest("id is required")
	}
	if _, parseErr := uuid.Parse(id); parseErr != nil {
		return nil, badRequest("id must be a valid uuid")
	}
	record, err := s.storeFor(normalized.WorkspaceID).GetByIDForUser(ctx, id, normalized.UserID)
	if err != nil {
		return nil, mapTransferStoreError("get transfer request", err)
	}
	return record, nil
}

// ListTransferRequests lists requests where the caller is initiator or recipient.
func (s *TransferRequestService) ListTransferRequests(ctx context.Context, actor TransferActor, input ListTransferRequestsInput) ([]store.TransferRequestRecord, int64, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return nil, 0, err
	}
	if input.Status != nil && *input.Status != "" && !store.IsTransferRequestStatus(*input.Status) {
		return nil, 0, badRequest("invalid status")
	}
	if input.ResourceType != nil && *input.ResourceType != "" && !store.IsTransferResourceType(*input.ResourceType) {
		return nil, 0, badRequest("invalid resource type")
	}
	limit := 0
	if input.Limit != nil {
		if *input.Limit < 1 || *input.Limit > store.TransferPendingListMaxLimit {
			return nil, 0, badRequest("limit must be between 1 and 100")
		}
		limit = *input.Limit
	}
	offset := 0
	if input.Offset != nil {
		if *input.Offset < 0 {
			return nil, 0, badRequest("offset must not be negative")
		}
		offset = *input.Offset
	}
	records, total, err := s.storeFor(normalized.WorkspaceID).ListForUser(ctx, store.TransferListOptions{
		UserID:       normalized.UserID,
		Status:       input.Status,
		ResourceType: input.ResourceType,
		Limit:        limit,
		Offset:       offset,
	})
	if err != nil {
		return nil, 0, mapTransferStoreError("list transfer requests", err)
	}
	return records, total, nil
}

func staleTransferRequest() error {
	return failedPrecondition("The resource changed since this request was created")
}

// revalidateTransferResource checks that the resource still belongs to the
// recorded previous owner inside the workspace, and (for reassignment
// requests) that the initiator still holds transfer authority.
func (s *TransferRequestService) revalidateTransferResource(
	ctx context.Context,
	actor TransferActor,
	record *store.TransferRequestRecord,
) error {
	if record.PreviousOwnerID == nil || strings.TrimSpace(*record.PreviousOwnerID) == "" {
		return staleTransferRequest()
	}
	if !isMemberTransferSupported(record.ResourceType) {
		return failedPrecondition(fmt.Sprintf("Member transfer is not supported for %s yet", record.ResourceType))
	}
	meta, err := store.NewWriter(s.db).LoadResourceMeta(ctx,
		identity.ResourceType(record.ResourceType), record.ResourceID)
	if err != nil {
		if errors.Is(err, store.ErrResourceNotFound) {
			return staleTransferRequest()
		}
		return internalError("reload transfer resource", err)
	}
	if meta.Deleted || meta.WorkspaceID != actor.WorkspaceID || meta.OwnerID != *record.PreviousOwnerID {
		return staleTransferRequest()
	}
	// A reassignment (primary owner moving someone else's resource) borrowed
	// the initiator's authority at creation; re-check it before accepting.
	if record.InitiatorID != nil && *record.InitiatorID != *record.PreviousOwnerID {
		initiatorReq, err := store.LoadPermissionContext(ctx, s.db, store.LoadRequest{
			ActorUserID:  *record.InitiatorID,
			WorkspaceID:  actor.WorkspaceID,
			ResourceType: identity.ResourceType(record.ResourceType),
			ResourceID:   record.ResourceID,
			Action:       identity.ActionTransfer,
		})
		if err != nil {
			if errors.Is(err, store.ErrResourceNotFound) {
				return staleTransferRequest()
			}
			return internalError("recheck initiator transfer authority", err)
		}
		if decision := identity.EvaluatePermission(initiatorReq); !decision.Allowed {
			return staleTransferRequest()
		}
	}
	return nil
}

// ApproveTransferRequest accepts one pending request as its recipient. The
// store performs recipient membership, resource ownership and reassignment
// authority checks, resource owner migration and linked notification settling
// in one transaction.
func (s *TransferRequestService) ApproveTransferRequest(ctx context.Context, actor TransferActor, id string) (*store.TransferRequestRecord, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return nil, err
	}
	if id == "" {
		return nil, badRequest("id is required")
	}
	if _, parseErr := uuid.Parse(id); parseErr != nil {
		return nil, badRequest("id must be a valid uuid")
	}
	updated, err := s.storeFor(normalized.WorkspaceID).Approve(ctx, id, normalized.UserID)
	if err != nil {
		return nil, mapTransferStoreError("approve transfer request", err)
	}
	return updated, nil
}

// RejectTransferRequest declines one pending request as its recipient.
func (s *TransferRequestService) RejectTransferRequest(ctx context.Context, actor TransferActor, id string) (*store.TransferRequestRecord, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return nil, err
	}
	if id == "" {
		return nil, badRequest("id is required")
	}
	if _, parseErr := uuid.Parse(id); parseErr != nil {
		return nil, badRequest("id must be a valid uuid")
	}
	storeFor := s.storeFor(normalized.WorkspaceID)
	record, err := storeFor.GetByIDForUser(ctx, id, normalized.UserID)
	if err != nil {
		return nil, mapTransferStoreError("get transfer request", err)
	}
	if record.RecipientID == nil || *record.RecipientID != normalized.UserID {
		return nil, notFoundMessage("Transfer request not found")
	}
	if record.Status == "expired" {
		return nil, failedPrecondition("This transfer request expired")
	}
	updated, err := storeFor.Reject(ctx, id, normalized.UserID)
	if err != nil {
		return nil, mapTransferStoreError("reject transfer request", err)
	}
	return updated, nil
}

// CancelTransferRequest withdraws one pending request as its initiator.
func (s *TransferRequestService) CancelTransferRequest(ctx context.Context, actor TransferActor, id string) (*store.TransferRequestRecord, error) {
	normalized, err := s.authorizeActor(ctx, actor)
	if err != nil {
		return nil, err
	}
	if id == "" {
		return nil, badRequest("id is required")
	}
	if _, parseErr := uuid.Parse(id); parseErr != nil {
		return nil, badRequest("id must be a valid uuid")
	}
	storeFor := s.storeFor(normalized.WorkspaceID)
	record, err := storeFor.GetByIDForUser(ctx, id, normalized.UserID)
	if err != nil {
		return nil, mapTransferStoreError("get transfer request", err)
	}
	if record.InitiatorID == nil || *record.InitiatorID != normalized.UserID {
		return nil, notFoundMessage("Transfer request not found")
	}
	if record.Status == "expired" {
		return nil, failedPrecondition("This transfer request expired")
	}
	updated, err := storeFor.Cancel(ctx, id, normalized.UserID)
	if err != nil {
		return nil, mapTransferStoreError("cancel transfer request", err)
	}
	return updated, nil
}
