package api

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
)

// Service is the app-layer contract consumed by ResourcePermissionHandler.
// *app.ResourcePermissionService is the production implementation; tests may
// substitute a fake without a database.
type Service interface {
	ResolveActor(ctx context.Context, userID, workspaceID string) (app.ActorContext, error)
	AddCollaborators(ctx context.Context, actor app.ActorContext, input app.AddCollaboratorsInput) (app.AddedCollaborators, error)
	GetGeneralAccess(ctx context.Context, actor app.ActorContext, resourceType identity.ResourceType, resourceID string) (app.GeneralAccess, error)
	ListCollaborators(ctx context.Context, actor app.ActorContext, resourceType identity.ResourceType, resourceID string) ([]app.Collaborator, error)
	RemoveCollaborator(ctx context.Context, actor app.ActorContext, resourceType identity.ResourceType, resourceID, targetUserID string) (app.DeletedResource, error)
	SetGeneralAccess(ctx context.Context, actor app.ActorContext, input app.SetGeneralAccessInput) (app.GeneralAccess, error)
}

var _ Service = (*app.ResourcePermissionService)(nil)
