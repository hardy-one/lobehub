package api

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func (h *KnowledgeBaseHandler) checkDocumentAction(
	ctx context.Context,
	actor *kernel.ActorContext,
	documentID string,
	action identity.Action,
) (wiring.DocumentActionDecision, error) {
	if h == nil || h.db == nil || h.documentAccess == nil || actor == nil {
		return wiring.DocumentActionDecision{Exists: true, Allowed: true}, nil
	}
	decision, err := h.documentAccess.CheckDocumentAction(
		ctx, appActor(actor), documentID, action,
	)
	if err != nil {
		return wiring.DocumentActionDecision{}, mapStoreError(err)
	}
	return decision, nil
}

func (h *KnowledgeBaseHandler) permissionWriter(
	actor *kernel.ActorContext,
	workspaceID string,
) *wiring.ResourcePermissionWriter {
	return wiring.NewResourcePermissionWriter(h.db, app.Actor{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceID,
	})
}

func mapPermissionOperationError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return newConnectError(connect.CodeCanceled, "request canceled")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return newConnectError(connect.CodeDeadlineExceeded, "request deadline exceeded")
	}
	return internalError()
}

func buildDocumentPermissionState(
	accessLevel string,
	creatorID string,
	visibility string,
	documentIDs []string,
) (*knowledgev1.SetDocumentVisibilityResponse, error) {
	mappedVisibility, err := mapDocumentVisibilityFromStore(visibility)
	if err != nil {
		return nil, err
	}
	generalAccess := "viewer"
	if accessLevel == "edit" {
		generalAccess = "editor"
	}
	return &knowledgev1.SetDocumentVisibilityResponse{
		State: &knowledgev1.DocumentPermissionState{
			AccessLevel:   accessLevel,
			CanManage:     true,
			CreatorId:     creatorID,
			GeneralAccess: generalAccess,
			Visibility:    mappedVisibility,
			DocumentIds:   append([]string(nil), documentIDs...),
		},
	}, nil
}

// SetDocumentVisibility toggles one workspace document's visibility.
func (h *KnowledgeBaseHandler) SetDocumentVisibility(
	ctx context.Context,
	req *connect.Request[knowledgev1.SetDocumentVisibilityRequest],
) (*connect.Response[knowledgev1.SetDocumentVisibilityResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := strings.TrimSpace(req.Msg.GetId())
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	visibility, err := mapDocumentVisibilityValue(req.Msg.GetVisibility())
	if err != nil {
		return nil, err
	}
	accessLevelInput, err := mapDocumentAccessLevelPtr(req.Msg.AccessLevel)
	if err != nil {
		return nil, err
	}
	if err := h.assertScopedPermission(ctx, actor, documentUpdatePermission); err != nil {
		return nil, err
	}
	if actor.WorkspaceID() == "" {
		return nil, invalidArgument("Document visibility only applies inside a workspace")
	}
	st, err := h.requestDocumentStore(actor)
	if err != nil {
		return nil, err
	}
	doc, err := st.FindByIDFull(ctx, id)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if doc == nil {
		return nil, notFoundWithMessage("Document not found")
	}
	decision, err := h.checkDocumentAction(ctx, actor, id, identity.ActionChangeVisibility)
	if err != nil {
		return nil, err
	}
	if !decision.Exists {
		return nil, notFoundWithMessage("Resource not found")
	}
	if !decision.Allowed {
		return nil, permissionDenied("You do not have permission to changeVisibility this resource")
	}

	workspaceID := actor.WorkspaceID()
	writer := h.permissionWriter(actor, workspaceID)
	if doc.Visibility == visibility {
		accessLevel := "edit"
		if visibility == "public" {
			if accessLevelInput != nil {
				accessLevel = *accessLevelInput
				if err := writer.SetAccessLevel(ctx, app.SetAccessLevelParams{
					WorkspaceID:  workspaceID,
					ResourceType: app.ResourceTypeDocument,
					ResourceID:   id,
					AccessLevel:  accessLevel,
					CreatedBy:    actor.UserID(),
				}); err != nil {
					return nil, mapPermissionOperationError(err)
				}
			} else {
				stored, getErr := writer.GetAccessLevel(
					ctx, workspaceID, app.ResourceTypeDocument, id,
				)
				if getErr != nil {
					return nil, mapPermissionOperationError(getErr)
				}
				if stored != nil {
					accessLevel = *stored
				}
			}
		}
		response, mapErr := buildDocumentPermissionState(
			accessLevel, doc.UserID, visibility, []string{id},
		)
		if mapErr != nil {
			return nil, internalError()
		}
		return connect.NewResponse(response), nil
	}

	resultIDs, err := st.SetVisibility(ctx, id, visibility)
	if err != nil {
		return nil, mapStoreError(err)
	}
	accessLevel := "edit"
	if visibility == "private" {
		remover := wiring.NewResourcePermissionRemover(h.db, app.Actor{
			UserID:      actor.UserID(),
			WorkspaceID: workspaceID,
		})
		if err := remover.RemoveAllResourcePermissions(
			ctx, workspaceID, app.ResourceTypeDocument, resultIDs,
		); err != nil {
			return nil, mapPermissionOperationError(err)
		}
	} else {
		staged, getErr := writer.GetAccessLevel(ctx, workspaceID, app.ResourceTypeDocument, id)
		if getErr != nil {
			return nil, mapPermissionOperationError(getErr)
		}
		if accessLevelInput != nil {
			accessLevel = *accessLevelInput
		} else if staged != nil {
			accessLevel = *staged
		}
		if err := writer.SetAccessLevel(ctx, app.SetAccessLevelParams{
			WorkspaceID:  workspaceID,
			ResourceType: app.ResourceTypeDocument,
			ResourceID:   id,
			AccessLevel:  accessLevel,
			CreatedBy:    actor.UserID(),
		}); err != nil {
			return nil, mapPermissionOperationError(err)
		}
	}
	response, mapErr := buildDocumentPermissionState(
		accessLevel, doc.UserID, visibility, resultIDs,
	)
	if mapErr != nil {
		return nil, internalError()
	}
	return connect.NewResponse(response), nil
}

// PublishDocumentToWorkspace publishes one document into its workspace.
func (h *KnowledgeBaseHandler) PublishDocumentToWorkspace(
	ctx context.Context,
	req *connect.Request[knowledgev1.PublishDocumentToWorkspaceRequest],
) (*connect.Response[knowledgev1.PublishDocumentToWorkspaceResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := strings.TrimSpace(req.Msg.GetId())
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	accessLevelInput, err := mapDocumentAccessLevelPtr(req.Msg.AccessLevel)
	if err != nil {
		return nil, err
	}
	if err := h.assertScopedPermission(ctx, actor, documentUpdatePermission); err != nil {
		return nil, err
	}
	st, err := h.requestDocumentStore(actor)
	if err != nil {
		return nil, err
	}
	doc, err := st.FindByIDFull(ctx, id)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if doc == nil {
		return nil, notFoundWithMessage("Document not found")
	}
	workspaceID := actor.WorkspaceID()
	if workspaceID != "" {
		decision, checkErr := h.checkDocumentAction(ctx, actor, id, identity.ActionChangeVisibility)
		if checkErr != nil {
			return nil, checkErr
		}
		if !decision.Exists {
			return nil, notFoundWithMessage("Resource not found")
		}
		if !decision.Allowed {
			return nil, permissionDenied(
				"You do not have permission to changeVisibility this resource",
			)
		}
	}
	resultIDs, err := st.SetVisibility(ctx, id, "public")
	if err != nil {
		return nil, mapStoreError(err)
	}
	if workspaceID != "" {
		writer := h.permissionWriter(actor, workspaceID)
		accessLevel := "edit"
		if accessLevelInput != nil {
			accessLevel = *accessLevelInput
		} else {
			staged, getErr := writer.GetAccessLevel(
				ctx, workspaceID, app.ResourceTypeDocument, id,
			)
			if getErr != nil {
				return nil, mapPermissionOperationError(getErr)
			}
			if staged != nil {
				accessLevel = *staged
			}
		}
		if err := writer.SetAccessLevel(ctx, app.SetAccessLevelParams{
			WorkspaceID:  workspaceID,
			ResourceType: app.ResourceTypeDocument,
			ResourceID:   id,
			AccessLevel:  accessLevel,
			CreatedBy:    actor.UserID(),
		}); err != nil {
			return nil, mapPermissionOperationError(err)
		}
	}
	return connect.NewResponse(&knowledgev1.PublishDocumentToWorkspaceResponse{
		DocumentIds: append([]string(nil), resultIDs...),
	}), nil
}
