package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// guardUpdateFile mirrors the baseline updateFile pre-flight: the file must
// exist in scope, must not be restricted knowledge-base content, a non-empty
// parent resolves by slug or id and must not be restricted KB content, and the
// resolved parent must not be the file's own page or below it. It returns the
// resolved parent document id when a parent was supplied.
func (h *FileServiceHandler) guardUpdateFile(
	ctx context.Context,
	actor *kernel.ActorContext,
	fileID string,
	value *knowledgev1.UpdateFileValue,
) (*string, error) {
	if h == nil || h.db == nil {
		return nil, nil
	}
	if err := h.assertFileUpdateScopedPermission(ctx, actor); err != nil {
		return nil, err
	}
	existing, err := h.readStore(actor).FindByID(ctx, fileID)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if existing == nil {
		return nil, fileNotFoundError()
	}
	if err := h.assertFileNotInRestrictedKnowledgeBase(ctx, actor, fileID); err != nil {
		return nil, err
	}
	if value == nil || value.ParentId == nil || *value.ParentId == "" {
		return nil, nil
	}
	rawParent := *value.ParentId
	documents := store.NewDocumentStore(h.db, store.DocumentStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: h.workspaceOption(actor),
	})
	parent, err := documents.FindBySlug(ctx, rawParent)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if parent == nil {
		parent, err = documents.FindByID(ctx, rawParent)
		if err != nil {
			return nil, mapStoreError(err)
		}
	}
	if parent == nil {
		return nil, newConnectError(connect.CodeNotFound, "Parent document not found")
	}
	if err := h.assertFileNotInRestrictedKnowledgeBase(ctx, actor, parent.ID); err != nil {
		return nil, err
	}
	if parent.FileID == fileID {
		return nil, invalidArgument("DOCUMENT_PARENT_SELF")
	}
	onChain, err := documents.IsFileOnParentChain(ctx, fileID, parent.ID)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if onChain {
		return nil, invalidArgument("DOCUMENT_PARENT_CYCLE")
	}
	resolved := parent.ID
	return &resolved, nil
}

func (h *FileServiceHandler) assertFileNotInRestrictedKnowledgeBase(
	ctx context.Context,
	actor *kernel.ActorContext,
	fileID string,
) error {
	if h == nil || h.db == nil || h.knowledgeBaseAccess == nil || actor == nil ||
		actor.WorkspaceID() == "" {
		return nil
	}
	err := h.knowledgeBaseAccess.AssertContentsNotInRestrictedKnowledgeBase(
		ctx,
		app.Actor{UserID: actor.UserID(), WorkspaceID: actor.WorkspaceID()},
		[]string{fileID},
	)
	if err == nil {
		return nil
	}
	if app.IsForbidden(err) {
		if appErr, ok := app.AsError(err); ok {
			return permissionDenied(appErr.Message())
		}
		return permissionDenied("Only knowledge base managers can view this file")
	}
	if errors.Is(err, context.Canceled) {
		return newConnectError(connect.CodeCanceled, "request canceled")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return newConnectError(connect.CodeDeadlineExceeded, "request deadline exceeded")
	}
	return internalError()
}

func (h *FileServiceHandler) assertFileUpdateScopedPermission(
	ctx context.Context,
	actor *kernel.ActorContext,
) error {
	if h == nil || h.db == nil || h.knowledgeBaseAccess == nil || actor == nil ||
		actor.WorkspaceID() == "" {
		return nil
	}
	err := h.knowledgeBaseAccess.AssertWorkspaceScopedPermission(
		ctx,
		app.Actor{UserID: actor.UserID(), WorkspaceID: actor.WorkspaceID()},
		"file:update",
	)
	if err == nil {
		return nil
	}
	if app.IsForbidden(err) {
		if appErr, ok := app.AsError(err); ok {
			return permissionDenied(appErr.Message())
		}
		return permissionDenied("You do not have permission to perform this action")
	}
	if errors.Is(err, context.Canceled) {
		return newConnectError(connect.CodeCanceled, "request canceled")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return newConnectError(connect.CodeDeadlineExceeded, "request deadline exceeded")
	}
	return internalError()
}
