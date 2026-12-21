package api

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

const (
	documentTransferForeignRowMessage  = "Only workspace owners can transfer a document tree containing others' content"
	documentNoTargetWriteAccessMessage = "No write access to target workspace"
	documentTransferSameScopeMessage   = "Cannot transfer document to the same workspace"
)

// TransferDocument transfers a document subtree to another workspace or
// personal scope.
func (h *KnowledgeBaseHandler) TransferDocument(
	ctx context.Context,
	req *connect.Request[knowledgev1.TransferDocumentRequest],
) (*connect.Response[knowledgev1.TransferDocumentResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	documentID := strings.TrimSpace(msg.GetDocumentId())
	if documentID == "" {
		return nil, invalidArgument("documentId is required")
	}
	targetVisibility, err := mapDocumentVisibility(msg.TargetVisibility)
	if err != nil {
		return nil, err
	}
	targetAccessLevel, err := mapDocumentAccessLevelPtr(msg.TargetAccessLevel)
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
	doc, err := st.FindByIDFull(ctx, documentID)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if doc == nil {
		return nil, notFoundWithMessage("Document not found")
	}

	currentWorkspace := actor.WorkspaceID()
	if currentWorkspace != "" {
		decision, checkErr := h.checkDocumentAction(ctx, actor, documentID, identity.ActionTransfer)
		if checkErr != nil {
			return nil, checkErr
		}
		if !decision.Exists {
			return nil, notFoundWithMessage("Resource not found")
		}
		if !decision.Allowed {
			return nil, permissionDenied("You do not have permission to transfer this resource")
		}
	}

	var targetWorkspace *string
	if msg.TargetWorkspaceId != nil {
		if trimmed := strings.TrimSpace(*msg.TargetWorkspaceId); trimmed != "" {
			targetWorkspace = &trimmed
		}
	}
	if (currentWorkspace == "" && targetWorkspace == nil) ||
		(targetWorkspace != nil && currentWorkspace == *targetWorkspace) {
		return nil, invalidArgument(documentTransferSameScopeMessage)
	}
	if targetWorkspace != nil {
		allowed, permErr := h.hasWorkspaceScopedPermission(
			ctx, actor, *targetWorkspace, documentCreatePermission,
		)
		if permErr != nil {
			return nil, permErr
		}
		if !allowed {
			return nil, permissionDenied(documentNoTargetWriteAccessMessage)
		}
	}

	forbidForeignRows := false
	if currentWorkspace != "" {
		owner, ownerErr := h.isWorkspaceOwner(ctx, actor)
		if ownerErr != nil {
			return nil, ownerErr
		}
		forbidForeignRows = !owner
	}
	resultIDs, err := st.TransferTo(
		ctx, documentID, targetWorkspace, actor.UserID(), targetVisibility, forbidForeignRows,
	)
	if errors.Is(err, store.ErrDocumentTransferForeignRows) {
		return nil, permissionDenied(documentTransferForeignRowMessage)
	}
	if err != nil {
		return nil, mapStoreError(err)
	}
	if currentWorkspace != "" {
		remover := wiring.NewResourcePermissionRemover(h.db, app.Actor{
			UserID:      actor.UserID(),
			WorkspaceID: currentWorkspace,
		})
		if err := remover.RemoveAllResourcePermissions(
			ctx, currentWorkspace, app.ResourceTypeDocument, resultIDs,
		); err != nil {
			return nil, mapPermissionOperationError(err)
		}
	}
	if targetWorkspace != nil && targetVisibility != nil && *targetVisibility == "public" {
		accessLevel := "edit"
		if targetAccessLevel != nil {
			accessLevel = *targetAccessLevel
		}
		writer := h.permissionWriter(actor, *targetWorkspace)
		for _, id := range resultIDs {
			if err := writer.SetAccessLevel(ctx, app.SetAccessLevelParams{
				WorkspaceID:  *targetWorkspace,
				ResourceType: app.ResourceTypeDocument,
				ResourceID:   id,
				AccessLevel:  accessLevel,
				CreatedBy:    actor.UserID(),
			}); err != nil {
				return nil, mapPermissionOperationError(err)
			}
		}
	}
	return connect.NewResponse(&knowledgev1.TransferDocumentResponse{
		DocumentIds: append([]string(nil), resultIDs...),
	}), nil
}
