package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity"
)

// LoadPermissionContextTx loads one identity.PermissionRequest on an existing
// transaction/connection so authorization re-validation sees the same
// snapshot and locks as the write that depends on it. Validation mirrors
// LoadPermissionContext; callers must pass the same clock semantics.
func LoadPermissionContextTx(
	ctx context.Context,
	tx *sql.Tx,
	req LoadRequest,
	now time.Time,
) (identity.PermissionRequest, error) {
	var out identity.PermissionRequest
	if tx == nil {
		return out, ErrNilDB
	}
	if !req.ResourceType.IsValid() {
		return out, fmt.Errorf("%w: %q", ErrUnsupportedResourceType, req.ResourceType)
	}
	if strings.TrimSpace(req.ResourceID) == "" {
		return out, fmt.Errorf("%w: resource ID is empty", ErrInvalidLoadRequest)
	}
	if now.IsZero() {
		now = time.Now()
	}
	workspaceID := strings.TrimSpace(req.WorkspaceID)
	q := New(tx)

	meta, err := loadResourceMeta(ctx, q, req.ResourceType, req.ResourceID)
	if err != nil {
		return out, err
	}
	out = identity.PermissionRequest{
		Actor: identity.Actor{UserID: req.ActorUserID},
		Workspace: identity.WorkspaceContext{
			WorkspaceID:           workspaceID,
			CallerAgentVisibility: req.CallerAgentVisibility,
			Membership:            identity.WorkspaceMembership{State: identity.MembershipStateNone},
		},
		Resource:             meta,
		Action:               req.Action,
		RequestedAccessLevel: req.RequestedAccessLevel,
	}

	if workspaceID != "" {
		membership, err := loadMembership(ctx, q, workspaceID, req.ActorUserID)
		if err != nil {
			return identity.PermissionRequest{}, err
		}
		out.Workspace.Membership = membership
		if membership.IsActive() {
			codes, err := resolveWorkspacePermissionCodes(
				ctx, q, req.ActorUserID, workspaceID, membership, now.UTC(),
			)
			if err != nil {
				return identity.PermissionRequest{}, err
			}
			out.Actor.PermissionCodes = codes
		}
	}

	if meta.WorkspaceID != "" {
		general, err := loadGeneralAccess(ctx, q, meta.WorkspaceID, req.ResourceType, req.ResourceID)
		if err != nil {
			return identity.PermissionRequest{}, err
		}
		out.GeneralAccess = general
		if req.ActorUserID != "" {
			grant, err := loadCollaboratorGrant(
				ctx, q, meta.WorkspaceID, req.ResourceType, req.ResourceID, req.ActorUserID,
			)
			if err != nil {
				return identity.PermissionRequest{}, err
			}
			out.CollaboratorGrant = grant
		}
	}

	if req.ShareReference != "" {
		share, err := loadShareState(
			ctx, q, req.ResourceType, req.ResourceID, req.ActorUserID, req.ShareReference,
		)
		if err != nil {
			return identity.PermissionRequest{}, err
		}
		out.Share = share
	}
	return out, nil
}
