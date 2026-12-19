package app

import (
	"context"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

// Actor is the verified identity and workspace scope supplied by the API
// adapter from kernel.ActorContext. Request payloads never carry a user id.
type Actor struct {
	UserID      string
	WorkspaceID string
}

func (a Actor) normalized() (Actor, error) {
	userID := strings.TrimSpace(a.UserID)
	if userID == "" {
		return Actor{}, unauthenticated("authentication required")
	}
	return Actor{
		UserID:      userID,
		WorkspaceID: strings.TrimSpace(a.WorkspaceID),
	}, nil
}

// scopeAccess describes the caller's effective scope for one operation.
type scopeAccess struct {
	workspace bool
	role      string
}

func personalActor(actor Actor) (Actor, error) {
	normalized, err := actor.normalized()
	if err != nil {
		return Actor{}, err
	}
	normalized.WorkspaceID = ""
	return normalized, nil
}

// workspaceScope requires a verified workspace id and an active membership
// row. When requireWrite is true a viewer is rejected.
func workspaceScope(
	ctx context.Context,
	members *store.MembershipStore,
	actor Actor,
	requireWrite bool,
) (Actor, string, error) {
	normalized, err := actor.normalized()
	if err != nil {
		return Actor{}, "", err
	}
	if normalized.WorkspaceID == "" {
		return Actor{}, "", failedPrecondition("workspace context is required")
	}
	role, err := members.ActiveRole(ctx, normalized.WorkspaceID, normalized.UserID)
	if err != nil {
		return Actor{}, "", mapStoreError("resolve workspace role", err)
	}
	if requireWrite && !core.CanWriteWorkspace(role) {
		return Actor{}, "", forbidden("workspace viewers cannot perform this action")
	}
	return normalized, role, nil
}

// contextScope selects workspace mode when the actor carries a workspace id
// and personal mode otherwise.
func contextScope(
	ctx context.Context,
	members *store.MembershipStore,
	actor Actor,
	requireWrite bool,
) (Actor, scopeAccess, error) {
	normalized, err := actor.normalized()
	if err != nil {
		return Actor{}, scopeAccess{}, err
	}
	if normalized.WorkspaceID == "" {
		return normalized, scopeAccess{}, nil
	}
	role, err := members.ActiveRole(ctx, normalized.WorkspaceID, normalized.UserID)
	if err != nil {
		return Actor{}, scopeAccess{}, mapStoreError("resolve workspace role", err)
	}
	if requireWrite && !core.CanWriteWorkspace(role) {
		return Actor{}, scopeAccess{}, forbidden("workspace viewers cannot perform this action")
	}
	return normalized, scopeAccess{workspace: true, role: role}, nil
}
